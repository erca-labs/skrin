package accounts

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/internal/engine"
	"app/internal/storage"
	"app/models"
)

// FolderKeyPrefix prefixes all Skrin-managed folder IDs in the sync engine.
const FolderKeyPrefix = "skrin-"

// ErrEngineUnavailable is returned when the sync engine cannot be reached.
var ErrEngineUnavailable = errors.New("sync engine is not reachable")

// FolderKey returns the canonical sync-engine folder ID for a Skrin folder.
func FolderKey(id int64) string {
	return FolderKeyPrefix + strconv.FormatInt(id, 10)
}

// ParseFolderKey extracts the Skrin folder ID from a sync-engine folder key.
func ParseFolderKey(key string) (int64, bool) {
	raw, ok := strings.CutPrefix(strings.TrimSpace(key), FolderKeyPrefix)
	if !ok || raw == "" {
		return 0, false
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}

	return id, true
}

// RemoveFolderFromEngine deletes a folder configuration from the sync engine without touching disk files.
func RemoveFolderFromEngine(ctx context.Context, eng engine.SyncEngine, folderID int64) error {
	if eng == nil || !eng.Ping(ctx) {
		return ErrEngineUnavailable
	}

	return eng.RemoveFolder(ctx, FolderKey(folderID))
}

// SyncFolderState reconciles a single folder in the sync engine against the database.
// Trashed, missing, or unshared folders (with no paired authorized devices) are removed from the engine;
// active folders are configured with the exact authorized devices and #38 folder direction.
func SyncFolderState(ctx context.Context, box *storage.Box, eng engine.SyncEngine, folderID int64) error {
	if eng == nil || !eng.Ping(ctx) {
		return ErrEngineUnavailable
	}

	folder, err := model.Query[models.Folder]().Find(ctx, folderID)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return eng.RemoveFolder(ctx, FolderKey(folderID))
		}
		return err
	}
	if folder.IsDeleted() {
		return eng.RemoveFolder(ctx, FolderKey(folderID))
	}

	var userIDs []int64
	sendReceive := true
	if folder.Kind == models.FolderKindPersonal {
		if folder.OwnerID != nil {
			userIDs = []int64{*folder.OwnerID}
		}
	} else {
		members, err := model.Query[models.FolderMember]().
			WhereEq("folder_id", folder.ID).
			Get(ctx)
		if err != nil {
			return err
		}
		sendReceive = false
		for _, m := range members {
			userIDs = append(userIDs, m.UserID)
			if m.Role == models.MemberRoleEditor {
				sendReceive = true
			}
		}
	}

	if len(userIDs) == 0 {
		return eng.RemoveFolder(ctx, FolderKey(folderID))
	}

	devices, err := syncedDevices(ctx, userIDs)
	if err != nil {
		return err
	}

	serverID, _ := eng.DeviceID(ctx)
	deviceIDs := make([]string, 0, len(devices))
	seen := make(map[string]struct{}, len(devices))
	var errs []error
	for _, d := range devices {
		id := strings.TrimSpace(d.EngineDeviceID)
		if id == "" || id == serverID {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		deviceIDs = append(deviceIDs, id)
		if err := eng.AddDevice(ctx, id, d.Name); err != nil {
			errs = append(errs, fmt.Errorf("add device %s: %w", id, err))
		}
	}

	if len(deviceIDs) == 0 {
		return eng.RemoveFolder(ctx, FolderKey(folderID))
	}

	root, err := box.FolderRoot(folder.DiskPath)
	if err != nil {
		return err
	}

	if err := eng.SyncFolder(ctx, FolderKey(folder.ID), root, deviceIDs, sendReceive); err != nil {
		errs = append(errs, fmt.Errorf("sync folder %s: %w", FolderKey(folder.ID), err))
	}

	return errors.Join(errs...)
}

// ReconcileEngine compares Syncthing's configured devices and Skrin folders against the database,
// adding missing devices/folders, updating folder device sets and sync directions, and removing
// stale devices and stale skrin-* folders.
func ReconcileEngine(ctx context.Context, box *storage.Box, eng engine.SyncEngine) error {
	if eng == nil || !eng.Ping(ctx) {
		return ErrEngineUnavailable
	}

	var errs []error
	if err := eng.EnsureOptions(ctx); err != nil {
		errs = append(errs, fmt.Errorf("ensure syncthing options: %w", err))
	}

	serverID, err := eng.DeviceID(ctx)
	if err != nil {
		return errors.Join(append(errs, fmt.Errorf("syncthing device id: %w", err))...)
	}

	// Devices of blocked accounts are left out, so they leave Syncthing and
	// come back when the account is unblocked.
	allDevices, err := syncedDevices(ctx, nil)
	if err != nil {
		return err
	}
	activeFolders, err := model.Query[models.Folder]().
		WhereNull("deleted_at").
		Get(ctx)
	if err != nil {
		return err
	}
	allMembers, err := model.Query[models.FolderMember]().Get(ctx)
	if err != nil {
		return err
	}

	knownDevices := make(map[string]models.Device, len(allDevices))
	devicesByUser := make(map[int64][]string)
	for _, d := range allDevices {
		id := strings.TrimSpace(d.EngineDeviceID)
		if id == "" || id == serverID {
			continue
		}
		knownDevices[id] = d
		devicesByUser[d.UserID] = append(devicesByUser[d.UserID], id)
	}

	membersByFolder := make(map[int64][]models.FolderMember)
	for _, m := range allMembers {
		membersByFolder[m.FolderID] = append(membersByFolder[m.FolderID], m)
	}

	configuredDevices, err := eng.ListDevices(ctx)
	if err != nil {
		return fmt.Errorf("list syncthing devices: %w", err)
	}
	configuredDeviceSet := make(map[string]struct{}, len(configuredDevices))
	for _, id := range configuredDevices {
		configuredDeviceSet[id] = struct{}{}
	}

	// Add paired devices missing from Syncthing.
	for id, dev := range knownDevices {
		if _, exists := configuredDeviceSet[id]; exists {
			continue
		}
		if err := eng.AddDevice(ctx, id, dev.Name); err != nil {
			errs = append(errs, fmt.Errorf("add device %s: %w", id, err))
		}
	}

	// Remove stale devices no longer in the database (never remove the server's own device ID).
	for _, id := range configuredDevices {
		if id == "" || id == serverID {
			continue
		}
		if _, ok := knownDevices[id]; !ok {
			if err := eng.RemoveDevice(ctx, id); err != nil {
				errs = append(errs, fmt.Errorf("remove device %s: %w", id, err))
			}
		}
	}

	configuredFolders, err := eng.ListFolders(ctx)
	if err != nil {
		errs = append(errs, fmt.Errorf("list syncthing folders: %w", err))
		return errors.Join(errs...)
	}

	desiredFolders := make(map[string]struct{}, len(activeFolders))
	for _, folder := range activeFolders {
		var deviceIDs []string
		sendReceive := true

		if folder.Kind == models.FolderKindPersonal {
			if folder.OwnerID != nil {
				deviceIDs = append(deviceIDs, devicesByUser[*folder.OwnerID]...)
			}
		} else {
			sendReceive = false
			for _, m := range membersByFolder[folder.ID] {
				if m.Role == models.MemberRoleEditor {
					sendReceive = true
				}
				deviceIDs = append(deviceIDs, devicesByUser[m.UserID]...)
			}
		}

		if len(deviceIDs) == 0 {
			continue
		}

		root, err := box.FolderRoot(folder.DiskPath)
		if err != nil {
			errs = append(errs, fmt.Errorf("resolve folder %d path: %w", folder.ID, err))
			continue
		}

		key := FolderKey(folder.ID)
		desiredFolders[key] = struct{}{}
		if err := eng.SyncFolder(ctx, key, root, deviceIDs, sendReceive); err != nil {
			errs = append(errs, fmt.Errorf("sync folder %s: %w", key, err))
			continue
		}
		if err := eng.ScanUnwatched(ctx, key); err != nil {
			errs = append(errs, fmt.Errorf("scan folder %s: %w", key, err))
		}
	}

	// Remove Skrin-managed folders that are trashed, deleted, or have no authorized paired devices.
	for _, fid := range configuredFolders {
		if !strings.HasPrefix(fid, FolderKeyPrefix) {
			continue
		}
		if _, keep := desiredFolders[fid]; !keep {
			if err := eng.RemoveFolder(ctx, fid); err != nil {
				errs = append(errs, fmt.Errorf("remove folder %s: %w", fid, err))
			}
		}
	}

	return errors.Join(errs...)
}
