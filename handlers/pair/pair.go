// Package pair handles stateless API pairing and heartbeats from the Mac agent.
package pair

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/accounts"
	"app/models"
	"app/services"
)

type pairRequest struct {
	Code           string `json:"code"`
	Name           string `json:"name"`
	EngineDeviceID string `json:"engine_device_id"`
}

type folderSpec struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Role      string `json:"role"`
	FolderID  string `json:"folder_id"`
	CanDelete bool   `json:"can_delete"`
}

func canDeleteFolder(user *models.User, folder models.Folder) bool {
	if user.IsOwner() {
		return true
	}

	return folder.OwnerID != nil && *folder.OwnerID == user.ID
}

type createFolderRequest struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

func Pair(r *web.Request) *web.Response {
	req, err := r.Bind[pairRequest]()
	if err != nil {
		return web.JSON(map[string]string{"error": "Invalid JSON body."}).WithStatus(http.StatusBadRequest)
	}

	code := strings.ToUpper(strings.TrimSpace(req.Code))
	engineID := strings.TrimSpace(req.EngineDeviceID)
	if code == "" || engineID == "" {
		return web.JSON(map[string]string{"error": "code and engine_device_id are required."}).WithStatus(http.StatusBadRequest)
	}

	token, err := model.Query[models.PairingToken]().
		WhereEq("token_hash", accounts.HashToken(code)).
		First(r)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return web.JSON(map[string]string{"error": "Invalid or expired pairing code."}).WithStatus(http.StatusUnauthorized)
		}

		return web.Fail(err)
	}
	now := date.Now(r)
	if token.IsUsed() || token.IsExpired(now) {
		return web.JSON(map[string]string{"error": "Invalid or expired pairing code."}).WithStatus(http.StatusUnauthorized)
	}

	user, err := model.Query[models.User]().Find(r, token.UserID)
	if err != nil {
		return web.Fail(err)
	}
	if user.IsBlocked() {
		return blockedResponse()
	}

	deviceToken, err := randomBearer()
	if err != nil {
		return web.Fail(err)
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = token.DeviceName
	}

	accessible, err := accounts.ListAccessibleFolders(r, &user)
	if err != nil {
		return web.Fail(err)
	}

	// Together, so that a failed pairing leaves the Mac's old token working.
	device, err := db.TransactionValue(r, func(ctx context.Context) (models.Device, error) {
		device, err := saveDevice(ctx, models.Device{
			UserID:         user.ID,
			Name:           name,
			Kind:           "mac",
			EngineDeviceID: engineID,
			TokenHash:      accounts.HashToken(deviceToken),
			LastSeenAt:     &now,
		})
		if err != nil {
			return models.Device{}, err
		}
		return device, model.Update(ctx, &token, db.Values{"used_at": now})
	})
	if errors.Is(err, errPairedToSomeoneElse) {
		return web.JSON(map[string]string{"error": "This Mac is paired to someone else. Remove it from their Devices page, then pair again."}).WithStatus(http.StatusConflict)
	}
	if err != nil {
		return web.Fail(err)
	}

	svc := services.From(r)
	svc.DisconnectAgentDeviceExceptToken(device.ID, device.TokenHash)
	serverID := reconcileEngine(r, &device, accessible)
	svc.PublishDeviceUpsert(device, false, "")

	specs := make([]folderSpec, 0, len(accessible))
	for _, a := range accessible {
		specs = append(specs, folderSpec{
			ID:        a.Folder.ID,
			Name:      a.Folder.Name,
			Kind:      a.Folder.Kind,
			Role:      a.Role,
			FolderID:  accounts.FolderKey(a.Folder.ID),
			CanDelete: canDeleteFolder(&user, a.Folder),
		})
	}

	return web.JSON(map[string]any{
		"device_id":        device.ID,
		"device_name":      device.Name,
		"device_token":     deviceToken,
		"server_device_id": serverID,
		"server_addresses": svc.Engine.AdvertisedAddresses(r.Host, svc.AppURL),
		"sync_options":     svc.Engine.NetworkOptions(),
		"folders":          specs,
	}).WithStatus(http.StatusCreated)
}

var errPairedToSomeoneElse = errors.New("the device is paired to someone else")

// saveDevice adds a newly paired device. A Mac that the same person paired
// before keeps its row and gets the new token, so the old one stops working.
func saveDevice(ctx context.Context, device models.Device) (models.Device, error) {
	existing, err := model.Query[models.Device]().WhereEq("engine_device_id", device.EngineDeviceID).First(ctx)
	if _, ok := errors.AsType[*db.NotFoundError](err); ok {
		err := model.Create(ctx, &device)
		return device, err
	}
	if err != nil {
		return models.Device{}, err
	}
	if existing.UserID != device.UserID {
		return models.Device{}, errPairedToSomeoneElse
	}

	err = model.Update(ctx, &existing, db.Values{
		"name":         device.Name,
		"token_hash":   device.TokenHash,
		"last_seen_at": device.LastSeenAt,
	})
	return existing, err
}

func Status(r *web.Request) *web.Response {
	device, user, ok, errRes := authenticateDevice(r)
	if !ok {
		return errRes
	}

	now := date.Now(r)
	_ = model.Update(r, &device, db.Values{"last_seen_at": now})

	accessible, err := accounts.ListAccessibleFolders(r, &user)
	if err != nil {
		return web.Fail(err)
	}

	specs := make([]folderSpec, 0, len(accessible))
	for _, a := range accessible {
		specs = append(specs, folderSpec{
			ID:        a.Folder.ID,
			Name:      a.Folder.Name,
			Kind:      a.Folder.Kind,
			Role:      a.Role,
			FolderID:  accounts.FolderKey(a.Folder.ID),
			CanDelete: canDeleteFolder(&user, a.Folder),
		})
	}

	svc := services.From(r)
	serverID := reconcileEngine(r, &device, accessible)

	return web.JSON(map[string]any{
		"device_id":        device.ID,
		"device_name":      device.Name,
		"paused":           device.Paused,
		"server_device_id": serverID,
		"server_addresses": svc.Engine.AdvertisedAddresses(r.Host, svc.AppURL),
		"sync_options":     svc.Engine.NetworkOptions(),
		"folders":          specs,
	})
}

const defaultAgentEventKeepAlive = 20 * time.Second

// Events opens a server-sent events stream that wakes a paired skrin-agent
// whenever its visible folders or folder metadata change on the server.
func Events(r *web.Request) *web.Response {
	device, user, ok, errRes := authenticateDevice(r)
	if !ok {
		return errRes
	}

	now := date.Now(r)
	_ = model.Update(r, &device, db.Values{"last_seen_at": now})

	svc := services.From(r)
	keepAlive := svc.AgentEventKeepAlive
	if keepAlive <= 0 {
		keepAlive = defaultAgentEventKeepAlive
	}

	return web.EventStream{
		KeepAlive:       keepAlive,
		WithoutEndEvent: true,
		Stream: func(send func(web.Event) error) error {
			sub := svc.SubscribeAgent(user.ID, device.ID, device.TokenHash)
			defer sub.Close()

			// Revalidate after subscribing so a device deletion, re-pair, or
			// account block that raced between auth and subscription cannot
			// leave a revoked stream open.
			if currentDevice, currentUser, stillValid, _ := authenticateDevice(r); !stillValid || currentDevice.ID != device.ID || currentUser.ID != user.ID {
				return nil
			}

			if err := send(web.Event{Name: "connected", Data: "{}"}); err != nil {
				return err
			}

			for {
				select {
				case <-r.Context().Done():
					return nil
				case <-sub.Closed:
					return nil
				case <-sub.Updates:
					if err := send(web.Event{Name: "folders-changed", Data: "{}"}); err != nil {
						return err
					}
				}
			}
		},
	}.Response()
}

func Heartbeat(r *web.Request) *web.Response {
	device, user, ok, errRes := authenticateDevice(r)
	if !ok {
		return errRes
	}

	now := date.Now(r)
	updates := db.Values{"last_seen_at": now}
	oldEngineID := strings.TrimSpace(device.EngineDeviceID)

	var payload struct {
		EngineDeviceID string `json:"engine_device_id"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&payload); err == nil {
			realID := strings.TrimSpace(payload.EngineDeviceID)
			if realID != "" && realID != device.EngineDeviceID {
				updates["engine_device_id"] = realID
			}
		}
	}

	if err := model.Update(r, &device, updates); err != nil {
		return web.Fail(err)
	}

	accessible, listErr := accounts.ListAccessibleFolders(r, &user)

	if oldEngineID != "" && oldEngineID != device.EngineDeviceID {
		svc := services.From(r)
		if !svc.Engine.Ping(r) {
			svc.MarkSyncDirty()
		} else {
			serverID, _ := svc.Engine.DeviceID(r)
			if oldEngineID != serverID {
				if err := svc.Engine.RemoveDevice(r, oldEngineID); err != nil {
					svc.MarkSyncDirty()
					slog.WarnContext(r, "syncthing could not remove a stale device", "device", oldEngineID, "error", err)
				}
			}
			if device.EngineDeviceID != "" {
				if err := svc.Engine.AddDevice(r, device.EngineDeviceID, device.Name); err != nil {
					svc.MarkSyncDirty()
					slog.WarnContext(r, "syncthing could not add a device", "device", device.EngineDeviceID, "error", err)
				}
			}
			if listErr == nil {
				for _, a := range accessible {
					if err := accounts.SyncFolderState(r, svc.Box, svc.Engine, a.Folder.ID); err != nil {
						svc.MarkSyncDirty()
						if !errors.Is(err, accounts.ErrEngineUnavailable) {
							slog.WarnContext(r, "syncthing could not update a folder", "folder", accounts.FolderKey(a.Folder.ID), "error", err)
						}
					}
				}
			}
		}
	}

	if listErr == nil {
		reconcileEngine(r, &device, accessible)
	}
	svc := services.From(r)
	connected := false
	if svc.Engine != nil && device.EngineDeviceID != "" && svc.Engine.Ping(r) {
		if st, err := svc.Engine.DeviceStatus(r, device.EngineDeviceID); err == nil {
			connected = st.Connected
		}
	}
	svc.PublishDeviceUpsert(device, connected, "")

	return web.NoContent()
}

// CreateFolder creates a private or shared top-level folder on behalf of a paired device.
func CreateFolder(r *web.Request) *web.Response {
	device, user, ok, errRes := authenticateDevice(r)
	if !ok {
		return errRes
	}

	req, err := r.Bind[createFolderRequest]()
	if err != nil {
		return web.JSON(map[string]string{"error": "Invalid JSON body."}).WithStatus(http.StatusBadRequest)
	}

	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 120 {
		return web.JSON(map[string]string{"error": "Folder name must be 1 to 120 characters."}).WithStatus(http.StatusBadRequest)
	}

	kind := strings.TrimSpace(req.Kind)
	if kind == "" {
		kind = models.FolderKindPersonal
	}
	if kind != models.FolderKindPersonal && kind != models.FolderKindShared {
		return web.JSON(map[string]string{"error": "kind must be personal or shared."}).WithStatus(http.StatusBadRequest)
	}

	box := services.From(r).Box
	var folder models.Folder
	if kind == models.FolderKindShared {
		folder, err = accounts.CreateSharedFolder(r, box, user.ID, name)
	} else {
		folder, err = accounts.CreatePersonalFolder(r, box, user.ID, name)
	}
	if err != nil {
		return web.Fail(err)
	}

	if accessible, listErr := accounts.ListAccessibleFolders(r, &user); listErr == nil {
		reconcileEngine(r, &device, accessible)
	}
	services.From(r).PublishFolderCreated(r, folder, "")

	return web.JSON(folderSpec{
		ID:        folder.ID,
		Name:      folder.Name,
		Kind:      folder.Kind,
		Role:      models.MemberRoleEditor,
		FolderID:  accounts.FolderKey(folder.ID),
		CanDelete: true,
	}).WithStatus(http.StatusCreated)
}

// DeleteFolder soft-deletes a top-level folder owned by the authenticated device's user (or, for the server's owner, a shared folder they're in).
func DeleteFolder(r *web.Request) *web.Response {
	_, user, ok, errRes := authenticateDevice(r)
	if !ok {
		return errRes
	}

	folderID, err := r.PathInt("folder")
	if err != nil {
		return web.JSON(map[string]string{"error": "Folder not found."}).WithStatus(http.StatusNotFound)
	}

	folder, err := model.Query[models.Folder]().
		WhereEq("id", folderID).
		WhereNull("deleted_at").
		First(r)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return web.JSON(map[string]string{"error": "Folder not found."}).WithStatus(http.StatusNotFound)
		}

		return web.Fail(err)
	}
	if allowed, err := accounts.CanManageFolder(r, &user, folder); err != nil {
		return web.Fail(err)
	} else if !allowed {
		return web.JSON(map[string]string{"error": "Only the folder owner can delete this folder."}).WithStatus(http.StatusForbidden)
	}

	now := date.Now(r)
	if err := model.Update(r, &folder, db.Values{"deleted_at": now}); err != nil {
		return web.Fail(err)
	}

	svc := services.From(r)
	if err := accounts.RemoveFolderFromEngine(r, svc.Engine, folder.ID); err != nil {
		svc.MarkSyncDirty()
		if !errors.Is(err, accounts.ErrEngineUnavailable) {
			slog.WarnContext(r, "syncthing could not remove a folder", "folder", accounts.FolderKey(folder.ID), "error", err)
		}
	}
	folder.DeletedAt = &now
	svc.PublishFolderDeleted(r, folder, "")

	return web.NoContent()
}

func reconcileIfDirty(r *web.Request) {
	svc := services.From(r)
	if !svc.SyncDirty() || !svc.Engine.Ping(r) {
		return
	}
	if err := svc.ReconcileIfDirty(r, func(ctx context.Context) error {
		return accounts.ReconcileEngine(ctx, svc.Box, svc.Engine)
	}); err != nil && !errors.Is(err, accounts.ErrEngineUnavailable) {
		slog.WarnContext(r, "syncthing could not be reconciled", "error", err)
	}
}

func reconcileEngine(r *web.Request, device *models.Device, accessible []accounts.AccessibleFolder) string {
	svc := services.From(r)
	if !svc.Engine.Ping(r) {
		svc.MarkSyncDirty()
		return ""
	}
	reconcileIfDirty(r)

	if err := svc.Engine.EnsureOptions(r); err != nil {
		svc.MarkSyncDirty()
		slog.WarnContext(r, "syncthing options could not be set", "error", err)
	}

	serverID, err := svc.Engine.DeviceID(r)
	if err != nil {
		svc.MarkSyncDirty()
		slog.WarnContext(r, "syncthing did not give its device ID", "error", err)
		return ""
	}
	if device.EngineDeviceID != "" {
		if err := svc.Engine.AddDevice(r, device.EngineDeviceID, device.Name); err != nil {
			svc.MarkSyncDirty()
			slog.WarnContext(r, "syncthing could not add a device", "device", device.EngineDeviceID, "error", err)
		}

		var viewerSharedIDs []int64
		for _, a := range accessible {
			if a.Folder.Kind == models.FolderKindShared && !a.CanEdit() {
				viewerSharedIDs = append(viewerSharedIDs, a.Folder.ID)
			}
		}
		sharedWithEditors, editorsErr := accounts.SharedFoldersWithEditors(r, viewerSharedIDs)
		if editorsErr != nil {
			svc.MarkSyncDirty()
			slog.WarnContext(r, "could not look up who can edit the shared folders", "error", editorsErr)
		}

		for _, a := range accessible {
			root, err := svc.Box.FolderRoot(a.Folder.DiskPath)
			if err != nil {
				continue
			}

			// Syncthing folder direction applies to the whole folder, not per device.
			// Keep shared folders sendreceive whenever any Editor exists so a Viewer's
			// check-in never blocks an Editor's changes; Viewer agents enforce receiveonly locally.
			sendReceive := true
			if a.Folder.Kind == models.FolderKindShared && !a.CanEdit() {
				if editorsErr != nil {
					continue
				}
				sendReceive = sharedWithEditors[a.Folder.ID]
			}

			if err := svc.Engine.ShareFolder(r, accounts.FolderKey(a.Folder.ID), root, device.EngineDeviceID, sendReceive); err != nil {
				svc.MarkSyncDirty()
				slog.WarnContext(r, "syncthing could not share a folder", "folder", accounts.FolderKey(a.Folder.ID), "error", err)
			}
		}
	}

	return serverID
}

func authenticateDevice(r *web.Request) (models.Device, models.User, bool, *web.Response) {
	authHeader := r.Header.Get("Authorization")
	rawToken, hasBearer := strings.CutPrefix(authHeader, "Bearer ")
	rawToken = strings.TrimSpace(rawToken)
	if !hasBearer || rawToken == "" {
		return models.Device{}, models.User{}, false, web.JSON(map[string]string{"error": "Missing bearer token."}).WithStatus(http.StatusUnauthorized)
	}

	device, err := model.Query[models.Device]().
		WhereEq("token_hash", accounts.HashToken(rawToken)).
		First(r)
	if err != nil {
		return models.Device{}, models.User{}, false, web.JSON(map[string]string{"error": "Invalid device token."}).WithStatus(http.StatusUnauthorized)
	}

	user, err := model.Query[models.User]().Find(r, device.UserID)
	if err != nil {
		return models.Device{}, models.User{}, false, web.JSON(map[string]string{"error": "Account not found."}).WithStatus(http.StatusUnauthorized)
	}
	// Every device route comes through here. The agent keeps its token on a
	// 403, so it syncs again once the account is unblocked.
	if user.IsBlocked() {
		return models.Device{}, models.User{}, false, blockedResponse()
	}

	return device, user, true, nil
}

func blockedResponse() *web.Response {
	return web.JSON(map[string]string{"error": accounts.BlockedMessage}).WithStatus(http.StatusForbidden)
}

func randomBearer() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}

	return "skrin_" + base64.RawURLEncoding.EncodeToString(buf), nil
}
