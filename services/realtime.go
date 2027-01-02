package services

import (
	"context"
	"errors"
	"log/slog"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/accounts"
	"app/internal/engine"
	"app/internal/realtime"
	"app/internal/storage"
	"app/models"
)

// ClientIDHeader is the optional per-tab origin header sent by browser mutations
// so the originating tab can suppress redundant remote-change toasts.
const ClientIDHeader = "X-Skrin-Client-ID"

type engineWatcherState struct {
	mu                  sync.Mutex
	cursor              int64
	anchored            bool
	everAnchored        bool
	needsRecoveryResync bool
	lastEngineUp        *bool
}

const (
	webEchoTTL        = 30 * time.Second
	webEchoMaxEntries = 256
)

type webEchoKey struct {
	folderID int64
	relPath  string
}

type webEchoRecord struct {
	exists      bool
	kind        string
	size        int64
	modTimeNano int64
	recordedAt  time.Time
}

// webEchoTracker records recent web-originated file mutations so subsequent
// Syncthing LocalChangeDetected / LocalIndexUpdated scans of the same write
// omit remote-change toast summaries while still publishing entry updates.
type webEchoTracker struct {
	mu      sync.Mutex
	entries map[webEchoKey]webEchoRecord
}

func newWebEchoTracker() *webEchoTracker {
	return &webEchoTracker{
		entries: make(map[webEchoKey]webEchoRecord),
	}
}

func (t *webEchoTracker) pruneLocked(now time.Time) {
	for k, rec := range t.entries {
		if now.Sub(rec.recordedAt) > webEchoTTL {
			delete(t.entries, k)
		}
	}
	if len(t.entries) <= webEchoMaxEntries {
		return
	}
	// Evict oldest entries if above cap.
	for len(t.entries) > webEchoMaxEntries {
		var oldestKey webEchoKey
		var oldestTime time.Time
		first := true
		for k, rec := range t.entries {
			if first || rec.recordedAt.Before(oldestTime) {
				oldestKey = k
				oldestTime = rec.recordedAt
				first = false
			}
		}
		delete(t.entries, oldestKey)
	}
}

func (t *webEchoTracker) record(folderID int64, upserts []storage.Entry, removed []string) {
	if t == nil || (len(upserts) == 0 && len(removed) == 0) {
		return
	}
	now := time.Now()
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.entries == nil {
		t.entries = make(map[webEchoKey]webEchoRecord)
	}
	for _, e := range upserts {
		t.entries[webEchoKey{folderID: folderID, relPath: e.Path}] = webEchoRecord{
			exists:      true,
			kind:        e.Kind,
			size:        e.Size,
			modTimeNano: e.ModifiedAt.UnixNano(),
			recordedAt:  now,
		}
	}
	for _, p := range removed {
		t.entries[webEchoKey{folderID: folderID, relPath: p}] = webEchoRecord{
			exists:     false,
			recordedAt: now,
		}
	}
	t.pruneLocked(now)
}

func (t *webEchoTracker) matchesAll(folderID int64, upserts []storage.Entry, removed []string) bool {
	if t == nil || (len(upserts) == 0 && len(removed) == 0) {
		return false
	}
	now := time.Now()
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.entries) == 0 {
		return false
	}
	for _, e := range upserts {
		rec, ok := t.entries[webEchoKey{folderID: folderID, relPath: e.Path}]
		if !ok || now.Sub(rec.recordedAt) > webEchoTTL {
			return false
		}
		if !rec.exists || rec.kind != e.Kind || rec.size != e.Size || rec.modTimeNano != e.ModifiedAt.UnixNano() {
			return false
		}
	}
	for _, p := range removed {
		rec, ok := t.entries[webEchoKey{folderID: folderID, relPath: p}]
		if !ok || now.Sub(rec.recordedAt) > webEchoTTL || rec.exists {
			return false
		}
	}
	return true
}

// OriginFromRequest extracts and sanitizes the per-tab client origin ID header.
func OriginFromRequest(r *web.Request) string {
	if r == nil {
		return ""
	}
	raw := strings.TrimSpace(r.Header.Get(ClientIDHeader))
	if len(raw) > 64 {
		raw = raw[:64]
	}
	return raw
}

// FolderAudienceWithGen captures the hub's revocation generation before querying
// folder membership and verifying the folder is not trashed, so concurrent
// revocations or folder deletions cannot leak events via stale snapshots.
func (s *Services) FolderAudienceWithGen(ctx context.Context, folder models.Folder) (viewers []int64, editors []int64, gen uint64) {
	if s != nil && s.Realtime != nil {
		gen = s.Realtime.AudienceGen()
	}
	fresh, err := model.Query[models.Folder]().Find(ctx, folder.ID)
	if err != nil || fresh.DeletedAt != nil {
		return nil, nil, gen
	}
	viewers, editors = s.FolderAudience(ctx, fresh)
	return viewers, editors, gen
}

// FolderAudience returns all users who can view folder and the subset who can edit it.
func (s *Services) FolderAudience(ctx context.Context, folder models.Folder) (viewers []int64, editors []int64) {
	if folder.Kind == models.FolderKindPersonal {
		if folder.OwnerID != nil {
			id := *folder.OwnerID
			return []int64{id}, []int64{id}
		}
		return nil, nil
	}

	members, err := model.Query[models.FolderMember]().
		WhereEq("folder_id", folder.ID).
		Get(ctx)
	if err != nil {
		slog.WarnContext(ctx, "could not look up folder members for realtime event", "folder", folder.ID, "error", err)
		if folder.OwnerID != nil {
			id := *folder.OwnerID
			return []int64{id}, []int64{id}
		}
		return nil, nil
	}

	viewSet := make(map[int64]struct{}, len(members)+1)
	editSet := make(map[int64]struct{}, len(members)+1)
	for _, m := range members {
		viewSet[m.UserID] = struct{}{}
		if m.Role == models.MemberRoleEditor {
			editSet[m.UserID] = struct{}{}
		}
	}

	viewers = make([]int64, 0, len(viewSet))
	for id := range viewSet {
		viewers = append(viewers, id)
	}
	editors = make([]int64, 0, len(editSet))
	for id := range editSet {
		editors = append(editors, id)
	}
	return viewers, editors
}

// PublishFolderFilesChanged inspects the changed/removed paths on disk, builds a typed
// delta payload, and publishes it to authorized folder users and any matching public shares.
func (s *Services) PublishFolderFilesChanged(
	ctx context.Context,
	folder models.Folder,
	origin string,
	changedPaths []string,
	removedPaths []string,
	renames []realtime.RenameDelta,
	summary *realtime.ChangeSummary,
) {
	if s == nil || s.Realtime == nil {
		return
	}

	// Capture recovery epoch before reading disk entries or cached folder stats so
	// an in-flight publish cannot overwrite a fresh recovery snapshot.
	recoveryEpoch := s.Realtime.RecoveryEpoch()

	root, err := s.Box.FolderRoot(folder.DiskPath)
	if err != nil {
		return
	}

	upserts := make([]storage.Entry, 0, len(changedPaths))
	removed := make([]string, 0, len(removedPaths))
	removedSet := make(map[string]struct{}, len(removedPaths))
	affectedDirs := map[string]struct{}{"": {}}

	addAncestors := func(rel string) {
		dir := parentRel(rel)
		for {
			affectedDirs[dir] = struct{}{}
			if dir == "" {
				break
			}
			dir = parentRel(dir)
		}
	}

	for _, raw := range removedPaths {
		p := storage.CleanExact(raw)
		if p == "" || storage.HasHiddenPart(p) {
			continue
		}
		if _, dup := removedSet[p]; dup {
			continue
		}
		removedSet[p] = struct{}{}
		removed = append(removed, p)
		addAncestors(p)
	}

	seenUpsert := make(map[string]struct{}, len(changedPaths))
	var primaryUpserts []storage.Entry
	for _, raw := range changedPaths {
		p := storage.CleanExact(raw)
		if p == "" || storage.HasHiddenPart(p) {
			continue
		}
		if _, dup := seenUpsert[p]; dup {
			continue
		}
		seenUpsert[p] = struct{}{}
		addAncestors(p)

		entry, ok, err := s.Box.StatEntry(root, p)
		if err != nil {
			continue
		}
		if ok {
			upserts = append(upserts, entry)
			primaryUpserts = append(primaryUpserts, entry)
			if entry.Kind == "dir" {
				affectedDirs[entry.Path] = struct{}{}
			}
			// Also upsert ancestor directories so newly created intermediate folders
			// (e.g. from nested uploads or restores) appear live in parent listings.
			for anc := parentRel(p); anc != ""; anc = parentRel(anc) {
				if _, seen := seenUpsert[anc]; seen {
					break
				}
				seenUpsert[anc] = struct{}{}
				if ancEntry, ancOK, ancErr := s.Box.StatEntry(root, anc); ancErr == nil && ancOK {
					upserts = append(upserts, ancEntry)
				}
			}
		} else {
			if _, dup := removedSet[p]; !dup {
				removedSet[p] = struct{}{}
				removed = append(removed, p)
			}
		}
	}

	for _, rn := range renames {
		if rn.From != "" {
			addAncestors(rn.From)
		}
		if rn.To != "" {
			addAncestors(rn.To)
		}
	}

	if len(upserts) == 0 && len(removed) == 0 && len(renames) == 0 {
		return
	}

	// Compute updated folder and affected directory sizes only when the folder
	// has already been counted, so a web mutation never forces a synchronous walk
	// on a network disk.
	var folderBytes *int64
	var conflictsCount *int
	var dirSizes map[string]int64
	if s.Box.HasStats(root) {
		if stats, err := s.Box.Stats(ctx, root); err == nil {
			total := stats.Bytes()
			folderBytes = &total
			c := stats.Conflicts()
			conflictsCount = &c
			dirSizes = make(map[string]int64, len(affectedDirs)*2)
			for dir := range affectedDirs {
				dTotal, children := stats.Sizes(dir)
				dirSizes[dir] = dTotal
				for childPath, childBytes := range children {
					dirSizes[childPath] = childBytes
				}
			}
		}
	}

	if origin != "" {
		s.webEcho.record(folder.ID, primaryUpserts, removed)
	} else if len(renames) == 0 && s.webEcho.matchesAll(folder.ID, primaryUpserts, removed) {
		// Suppress remote-change toast summary when Syncthing scans a file state
		// that was just written by a web request; keep the entry update itself.
		summary = nil
	} else if summary == nil {
		summary = inferSummary(primaryUpserts, removed, renames)
	}
	if origin != "" && summary == nil {
		summary = inferSummary(primaryUpserts, removed, renames)
	}

	viewers, _, audienceGen := s.FolderAudienceWithGen(ctx, folder)
	if len(viewers) == 0 {
		return
	}
	s.Realtime.PublishFolderEntriesWithGen(viewers, audienceGen, recoveryEpoch, origin, realtime.FolderEntriesPayload{
		FolderID:       folder.ID,
		FolderName:     folder.Name,
		Upserts:        upserts,
		Removed:        removed,
		Renames:        renames,
		FolderBytes:    folderBytes,
		DirSizes:       dirSizes,
		ConflictsCount: conflictsCount,
		Summary:        summary,
	})

	if s.Realtime.RecoveryEpoch() != recoveryEpoch {
		return
	}
	s.publishMatchingViewShares(ctx, folder, origin, upserts, removed, renames)
}

func (s *Services) publishMatchingViewShares(
	ctx context.Context,
	folder models.Folder,
	origin string,
	upserts []storage.Entry,
	removed []string,
	renames []realtime.RenameDelta,
) {
	if s.Realtime.ShareSubscriberCount() == 0 {
		return
	}

	shares, err := model.Query[models.Share]().
		WhereEq("folder_id", folder.ID).
		WhereEq("mode", models.ShareModeView).
		Get(ctx)
	if err != nil || len(shares) == 0 {
		return
	}

	now := date.Now(ctx)
	for _, share := range shares {
		if share.IsExpired(now) {
			s.Realtime.RevokeShare(share.ID, realtime.ReasonShareExpired)
			continue
		}

		sharePrefix := storage.CleanExact(share.Path)
		if share.Kind == models.EntryKindFile {
			if isPathRemovedOrAncestor(sharePrefix, removed) {
				s.Realtime.RevokeShare(share.ID, realtime.ReasonShareUnavailable)
				continue
			}
			for _, e := range upserts {
				if e.Path == sharePrefix {
					sz := e.Size
					s.Realtime.PublishShareEntries(share.ID, origin, realtime.ShareEntriesPayload{
						Kind: models.EntryKindFile,
						Size: &sz,
						Summary: &realtime.ChangeSummary{
							Action: "changed",
							Count:  1,
							Name:   share.Name,
						},
					})
					break
				}
			}
			continue
		}

		// Directory share: check whether the shared root itself or an ancestor was removed.
		if sharePrefix != "" && isPathRemovedOrAncestor(sharePrefix, removed) {
			s.Realtime.RevokeShare(share.ID, realtime.ReasonShareUnavailable)
			continue
		}

		var shareUpserts []storage.Entry
		for _, e := range upserts {
			rel, ok := relToShareRoot(e.Path, sharePrefix)
			if !ok || strings.Contains(rel, "/") {
				continue
			}
			clipped := e
			clipped.Path = rel
			shareUpserts = append(shareUpserts, clipped)
		}

		var shareRemoved []string
		for _, p := range removed {
			rel, ok := relToShareRoot(p, sharePrefix)
			if !ok || strings.Contains(rel, "/") {
				continue
			}
			shareRemoved = append(shareRemoved, rel)
		}

		var shareRenames []realtime.RenameDelta
		for _, rn := range renames {
			fromRel, fromOK := relToShareRoot(rn.From, sharePrefix)
			toRel, toOK := relToShareRoot(rn.To, sharePrefix)
			if fromOK && toOK && !strings.Contains(fromRel, "/") && !strings.Contains(toRel, "/") {
				shareRenames = append(shareRenames, realtime.RenameDelta{From: fromRel, To: toRel})
			}
		}

		if len(shareUpserts) == 0 && len(shareRemoved) == 0 && len(shareRenames) == 0 {
			continue
		}

		s.Realtime.PublishShareEntries(share.ID, origin, realtime.ShareEntriesPayload{
			Kind:    models.EntryKindDir,
			Upserts: shareUpserts,
			Removed: shareRemoved,
			Renames: shareRenames,
			Summary: inferSummary(shareUpserts, shareRemoved, shareRenames),
		})
	}
}

// PublishFolderCreated broadcasts a newly created folder to its owner (and members) and wakes agents.
func (s *Services) PublishFolderCreated(ctx context.Context, folder models.Folder, origin string) {
	if s == nil || s.Realtime == nil {
		return
	}
	viewers, _, audienceGen := s.FolderAudienceWithGen(ctx, folder)
	for _, uid := range viewers {
		card, ok := s.folderCardForUser(ctx, uid, folder)
		if !ok {
			continue
		}
		s.Realtime.PublishToUsersForFolder([]int64{uid}, folder.ID, audienceGen, realtime.Message{
			Type:   realtime.TypeFoldersChanged,
			Origin: origin,
			Payload: realtime.FoldersChangedPayload{
				Action:     "upsert",
				Folder:     &card,
				FolderID:   folder.ID,
				FolderName: folder.Name,
			},
		})
	}
	s.NotifyAgentUsers(viewers...)
}

// PublishFolderMemberChanged notifies targetUserID that they were added or their role changed.
func (s *Services) PublishFolderMemberChanged(ctx context.Context, folder models.Folder, targetUserID int64, role, origin string) {
	if s == nil || s.Realtime == nil {
		return
	}
	// If demoted from editor to viewer, invalidate editor-only retained/in-flight events
	// and revoke any active drop links created by this user before publishing the viewer card.
	if role != models.MemberRoleEditor {
		s.Realtime.DemoteFolderMember(folder.ID, targetUserID)
		s.revokeSharesForMaker(ctx, folder.ID, targetUserID, models.ShareModeDrop, realtime.ReasonShareUnavailable)
	}
	card, ok := s.folderCardForUser(ctx, targetUserID, folder)
	if !ok {
		card = realtime.FolderCardPayload{
			ID:   folder.ID,
			Name: folder.Name,
			Kind: folder.Kind,
			Role: role,
		}
	}
	s.Realtime.PublishToUsers([]int64{targetUserID}, realtime.Message{
		Type:   realtime.TypeFoldersChanged,
		Origin: origin,
		Payload: realtime.FoldersChangedPayload{
			Action:     "upsert",
			Folder:     &card,
			FolderID:   folder.ID,
			FolderName: folder.Name,
		},
	})
	s.NotifyAgentUsers(targetUserID)
}

// PublishFolderMemberRemoved immediately revokes targetUserID's WebSockets for folder access
// and revokes any active public shares they created on the folder.
func (s *Services) PublishFolderMemberRemoved(ctx context.Context, folder models.Folder, targetUserID int64) {
	if s == nil || s.Realtime == nil {
		return
	}
	s.Realtime.RevokeFolderAccess(folder.ID, []int64{targetUserID}, realtime.ReasonFolderUnshared)
	s.revokeSharesForMaker(ctx, folder.ID, targetUserID, "", realtime.ReasonShareUnavailable)
	s.NotifyAgentUsers(targetUserID)
}

// PublishFolderDeleted immediately revokes WebSocket connections of everyone with access to folder,
// revokes all public shares on folder, wakes agents, and publishes the Trash folder entry to its owner.
func (s *Services) PublishFolderDeleted(ctx context.Context, folder models.Folder, origin string) {
	if s == nil || s.Realtime == nil {
		return
	}
	viewers, _ := s.FolderAudience(ctx, folder)
	s.Realtime.RevokeFolderAccess(folder.ID, viewers, realtime.ReasonFolderDeleted)
	s.revokeSharesForFolder(ctx, folder.ID, realtime.ReasonShareUnavailable)
	s.NotifyAgentUsers(viewers...)

	if folder.OwnerID != nil {
		deletedAt := ""
		if folder.DeletedAt != nil {
			deletedAt = folder.DeletedAt.UTC().Format("2006-01-02T15:04:05Z")
		}
		var folderSizes map[int64]int64
		if root, err := s.Box.FolderRoot(folder.DiskPath); err == nil && s.Box.HasStats(root) {
			if stats, err := s.Box.Stats(ctx, root); err == nil {
				folderSizes = map[int64]int64{folder.ID: stats.Bytes()}
			}
		}
		s.Realtime.PublishToUsers([]int64{*folder.OwnerID}, realtime.Message{
			Type:   realtime.TypeTrashChanged,
			Origin: origin,
			Payload: realtime.TrashChangedPayload{
				FolderID: folder.ID,
				FolderUpserts: []realtime.TrashFolderPayload{{
					ID:        folder.ID,
					Name:      folder.Name,
					Kind:      folder.Kind,
					DeletedAt: deletedAt,
				}},
				FolderSizes: folderSizes,
			},
		})
	}
}

// PublishFolderRestored notifies authorized users that a trashed folder is active again.
func (s *Services) PublishFolderRestored(ctx context.Context, folder models.Folder, origin string) {
	if s == nil || s.Realtime == nil {
		return
	}
	s.PublishFolderCreated(ctx, folder, origin)
	if folder.OwnerID != nil {
		s.Realtime.PublishToUsers([]int64{*folder.OwnerID}, realtime.Message{
			Type:   realtime.TypeTrashChanged,
			Origin: origin,
			Payload: realtime.TrashChangedPayload{
				FolderID:         folder.ID,
				RemovedFolderIDs: []int64{folder.ID},
			},
		})
	}
}

// PublishTrashFolderDestroyed notifies the folder's owner that a trashed folder was permanently deleted.
func (s *Services) PublishTrashFolderDestroyed(ownerID, folderID int64, origin string) {
	if s == nil || s.Realtime == nil || ownerID <= 0 {
		return
	}
	s.Realtime.PublishToUsers([]int64{ownerID}, realtime.Message{
		Type:   realtime.TypeTrashChanged,
		Origin: origin,
		Payload: realtime.TrashChangedPayload{
			FolderID:         folderID,
			RemovedFolderIDs: []int64{folderID},
		},
	})
}

// PublishTrashItemAdded notifies editors of folder that an item was moved to Trash.
func (s *Services) PublishTrashItemAdded(ctx context.Context, folder models.Folder, item models.TrashItem, origin string) {
	if s == nil || s.Realtime == nil {
		return
	}
	_, editors, audienceGen := s.FolderAudienceWithGen(ctx, folder)
	s.Realtime.PublishToEditorsForFolder(editors, folder.ID, audienceGen, realtime.Message{
		Type:   realtime.TypeTrashChanged,
		Origin: origin,
		Payload: realtime.TrashChangedPayload{
			FolderID: folder.ID,
			Upserts: []realtime.TrashItemPayload{{
				ID:           item.ID,
				FolderID:     item.FolderID,
				FolderName:   folder.Name,
				Name:         item.Name,
				OriginalPath: item.OriginalPath,
				Kind:         item.Kind,
				Size:         item.Size,
				DeletedAt:    item.DeletedAt.UTC().Format("2006-01-02T15:04:05Z"),
			}},
		},
	})
}

// PublishTrashItemRemoved notifies editors of folder that a Trash item was restored or permanently deleted.
func (s *Services) PublishTrashItemRemoved(ctx context.Context, folder models.Folder, itemID int64, origin string) {
	if s == nil || s.Realtime == nil {
		return
	}
	_, editors, audienceGen := s.FolderAudienceWithGen(ctx, folder)
	s.Realtime.PublishToEditorsForFolder(editors, folder.ID, audienceGen, realtime.Message{
		Type:   realtime.TypeTrashChanged,
		Origin: origin,
		Payload: realtime.TrashChangedPayload{
			FolderID:   folder.ID,
			RemovedIDs: []int64{itemID},
		},
	})
}

// PublishSyncedTrashRemoved notifies editors of folder that a Mac-deleted file was restored or permanently deleted.
func (s *Services) PublishSyncedTrashRemoved(ctx context.Context, folder models.Folder, originalPath, origin string) {
	if s == nil || s.Realtime == nil {
		return
	}
	_, editors, audienceGen := s.FolderAudienceWithGen(ctx, folder)
	s.Realtime.PublishToEditorsForFolder(editors, folder.ID, audienceGen, realtime.Message{
		Type:   realtime.TypeTrashChanged,
		Origin: origin,
		Payload: realtime.TrashChangedPayload{
			FolderID: folder.ID,
			RemovedSynced: []realtime.SyncedTrashKey{{
				FolderID:     folder.ID,
				OriginalPath: originalPath,
			}},
		},
	})
}

// PublishVersionsAndSyncedTrash broadcasts updated .stversions history and Mac-deleted Trash entries for folder.
func (s *Services) PublishVersionsAndSyncedTrash(ctx context.Context, folder models.Folder, origin string) {
	if s == nil || s.Realtime == nil {
		return
	}
	root, err := s.Box.FolderRoot(folder.DiskPath)
	if err != nil {
		return
	}
	stats, err := s.Box.Stats(ctx, root)
	if err != nil {
		return
	}
	trashed, err := TrashedPaths(ctx, folder.ID)
	if err != nil {
		return
	}
	deleted, earlier, err := storage.SplitVersions(root, stats, trashed)
	if err != nil {
		return
	}

	_, editors, audienceGen := s.FolderAudienceWithGen(ctx, folder)
	if len(editors) == 0 {
		return
	}

	synced := make([]realtime.SyncedTrashItemPayload, 0, len(deleted))
	for _, e := range deleted {
		synced = append(synced, realtime.SyncedTrashItemPayload{
			FolderID:     folder.ID,
			FolderName:   folder.Name,
			Name:         e.Name,
			OriginalPath: e.OriginalPath,
			Kind:         models.EntryKindFile,
			Size:         e.Size,
			DeletedAt:    e.SavedAt.UTC().Format("2006-01-02T15:04:05Z"),
		})
	}
	folderID := folder.ID
	s.Realtime.PublishToEditorsForFolder(editors, folder.ID, audienceGen, realtime.Message{
		Type:   realtime.TypeTrashChanged,
		Origin: origin,
		Payload: realtime.TrashChangedPayload{
			FolderID:       folder.ID,
			SyncedFolderID: &folderID,
			SyncedItems:    synced,
		},
	})

	versions := make([]realtime.VersionPayload, 0, len(earlier))
	for _, e := range earlier {
		versions = append(versions, realtime.VersionPayload{
			FolderID:     folder.ID,
			FolderName:   folder.Name,
			VersionPath:  e.VersionPath,
			OriginalPath: e.OriginalPath,
			Name:         e.Name,
			Size:         e.Size,
			SavedAt:      e.SavedAt.UTC().Format("2006-01-02T15:04:05Z"),
		})
	}
	s.Realtime.PublishToEditorsForFolder(editors, folder.ID, audienceGen, realtime.Message{
		Type:   realtime.TypeHistoryChanged,
		Origin: origin,
		Payload: realtime.HistoryChangedPayload{
			FolderID: folder.ID,
			Versions: versions,
		},
	})
}

// PublishConflictsChanged broadcasts the current conflicts for folder and updates each editor's total count.
func (s *Services) PublishConflictsChanged(ctx context.Context, folder models.Folder, origin string) {
	if s == nil || s.Realtime == nil {
		return
	}
	root, err := s.Box.FolderRoot(folder.DiskPath)
	if err != nil {
		return
	}
	entries, err := storage.ListConflicts(root)
	if err != nil {
		return
	}

	conflicts := make([]realtime.ConflictPayload, 0, len(entries))
	for _, c := range entries {
		origMod := ""
		if c.OriginalExists {
			origMod = c.OriginalModified.UTC().Format("2006-01-02T15:04:05Z")
		}
		conflicts = append(conflicts, realtime.ConflictPayload{
			FolderID:         folder.ID,
			FolderName:       folder.Name,
			ConflictPath:     c.ConflictPath,
			OriginalPath:     c.OriginalPath,
			Name:             c.Name,
			ConflictSize:     c.ConflictSize,
			OriginalSize:     c.OriginalSize,
			OriginalExists:   c.OriginalExists,
			ConflictModified: c.ConflictModified.UTC().Format("2006-01-02T15:04:05Z"),
			OriginalModified: origMod,
			CreatedLabel:     c.CreatedLabel,
		})
	}

	_, editors, audienceGen := s.FolderAudienceWithGen(ctx, folder)
	for _, uid := range editors {
		total := s.countUserConflicts(ctx, uid)
		s.Realtime.PublishToEditorsForFolder([]int64{uid}, folder.ID, audienceGen, realtime.Message{
			Type:   realtime.TypeConflictsChanged,
			Origin: origin,
			Payload: realtime.ConflictsChangedPayload{
				FolderID:       folder.ID,
				Conflicts:      conflicts,
				TotalConflicts: &total,
			},
		})
		s.Realtime.PublishToUsers([]int64{uid}, realtime.Message{
			Type:   realtime.TypeEngineStatus,
			Origin: origin,
			Payload: realtime.EngineStatusPayload{
				ConflictsCount: &total,
			},
		})
	}
}

// PublishDeviceUpsert broadcasts a device creation, heartbeat, or online/offline transition to its owner.
func (s *Services) PublishDeviceUpsert(device models.Device, connected bool, origin string) {
	if s == nil || s.Realtime == nil {
		return
	}
	lastSeen := ""
	if device.LastSeenAt != nil {
		lastSeen = device.LastSeenAt.UTC().Format(time.RFC3339)
	}
	s.Realtime.PublishToUsers([]int64{device.UserID}, realtime.Message{
		Type:   realtime.TypeDevicesChanged,
		Origin: origin,
		Payload: realtime.DevicesChangedPayload{
			Upserts: []realtime.DevicePayload{{
				ID:         device.ID,
				Name:       device.Name,
				Kind:       device.Kind,
				Connected:  connected,
				Paused:     device.Paused,
				LastSeenAt: lastSeen,
			}},
		},
	})
}

// PublishDeviceRemoved broadcasts a device removal to its owner.
func (s *Services) PublishDeviceRemoved(userID, deviceID int64, origin string) {
	if s == nil || s.Realtime == nil {
		return
	}
	s.Realtime.PublishToUsers([]int64{userID}, realtime.Message{
		Type:   realtime.TypeDevicesChanged,
		Origin: origin,
		Payload: realtime.DevicesChangedPayload{
			RemovedIDs: []int64{deviceID},
		},
	})
}

// PublishShareCreated broadcasts a new or updated share to users with access to its folder.
func (s *Services) PublishShareCreated(ctx context.Context, folder models.Folder, share models.Share, origin string) {
	if s == nil || s.Realtime == nil {
		return
	}
	exp := ""
	if share.ExpiresAt != nil {
		exp = share.ExpiresAt.UTC().Format(time.RFC3339)
	}
	viewers, _, audienceGen := s.FolderAudienceWithGen(ctx, folder)
	s.Realtime.PublishToUsersForFolder(viewers, folder.ID, audienceGen, realtime.Message{
		Type:   realtime.TypeSharesChanged,
		Origin: origin,
		Payload: realtime.SharesChangedPayload{
			FolderID: folder.ID,
			Upserts: []realtime.ShareItemPayload{{
				ID:            share.ID,
				FolderID:      share.FolderID,
				FolderName:    folder.Name,
				Path:          share.Path,
				Name:          share.Name,
				Kind:          share.Kind,
				Mode:          share.Mode,
				URL:           "/s/" + share.Slug,
				HasPassword:   share.HasPassword(),
				ExpiresAt:     exp,
				DownloadCount: share.DownloadCount,
				UploadCount:   share.UploadCount,
				MaxBytes:      share.EffectiveDropMaxBytes(),
				UploadedBytes: share.UploadedBytes,
			}},
		},
	})
}

// PublishShareRemoved revokes public share WebSockets and updates authenticated Shares pages.
func (s *Services) PublishShareRemoved(ctx context.Context, folder models.Folder, shareID int64, origin string) {
	if s == nil || s.Realtime == nil {
		return
	}
	s.Realtime.RevokeShare(shareID, realtime.ReasonShareDeleted)
	viewers, _, audienceGen := s.FolderAudienceWithGen(ctx, folder)
	s.Realtime.PublishToUsersForFolder(viewers, folder.ID, audienceGen, realtime.Message{
		Type:   realtime.TypeSharesChanged,
		Origin: origin,
		Payload: realtime.SharesChangedPayload{
			FolderID:   folder.ID,
			RemovedIDs: []int64{shareID},
		},
	})
}

// PublishShareDropQuota broadcasts updated drop-box quota counters to /s/{slug}/ws subscribers
// and updates the authenticated Shares page for folder users.
func (s *Services) PublishShareDropQuota(ctx context.Context, folder models.Folder, shareID int64, origin string) {
	if s == nil || s.Realtime == nil {
		return
	}
	fresh, err := model.Query[models.Share]().Find(ctx, shareID)
	if err != nil {
		return
	}
	maxBytes := fresh.EffectiveDropMaxBytes()
	usedBytes := fresh.UploadedBytes
	if s.Uploads != nil {
		usedBytes += s.Uploads.InFlightShareBytes(fresh.ID)
	}
	remainingBytes := max(int64(0), maxBytes-usedBytes)

	s.Realtime.PublishToShare(fresh.ID, realtime.Message{
		Type:   realtime.TypeShareDrop,
		Origin: origin,
		Payload: realtime.ShareDropPayload{
			MaxBytes:       maxBytes,
			UploadedBytes:  fresh.UploadedBytes,
			RemainingBytes: remainingBytes,
		},
	})
	s.PublishShareCreated(ctx, folder, fresh, origin)
}

// PublishUserRevoked immediately revokes all browser WebSockets, skrin-agent streams,
// and active public shares created by userID.
func (s *Services) PublishUserRevoked(ctx context.Context, userID int64, reason string) {
	if s == nil || s.Realtime == nil {
		return
	}
	s.Realtime.RevokeUser(userID, reason)

	shares, err := model.Query[models.Share]().WhereEq("created_by", userID).Get(ctx)
	if err == nil {
		for _, sh := range shares {
			s.Realtime.RevokeShare(sh.ID, realtime.ReasonShareUnavailable)
		}
	}
}

// PublishSessionRevoked immediately revokes browser WebSockets tied to sessionID.
func (s *Services) PublishSessionRevoked(userID int64, sessionID string) {
	if s == nil || s.Realtime == nil {
		return
	}
	s.Realtime.RevokeSession(userID, sessionID, realtime.ReasonSessionRevoked)
}

// PublishOtherSessionsRevoked immediately revokes browser WebSockets for userID other than keepSessionID.
func (s *Services) PublishOtherSessionsRevoked(userID int64, keepSessionID string) {
	if s == nil || s.Realtime == nil {
		return
	}
	s.Realtime.RevokeOtherSessions(userID, keepSessionID, realtime.ReasonSessionRevoked)
}

// PollEngineEventsOnce checks sync-engine health, broadcasts up/down transitions, and long-polls
// the transfer engine for normalized file/device events.
func (s *Services) PollEngineEventsOnce(ctx context.Context, timeout time.Duration) error {
	if s == nil || s.Engine == nil || s.Realtime == nil || s.engineWatcher == nil {
		return nil
	}

	s.engineWatcher.mu.Lock()
	defer s.engineWatcher.mu.Unlock()

	pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	engineUp := s.Engine.Ping(pingCtx)
	cancel()

	if s.engineWatcher.lastEngineUp == nil || *s.engineWatcher.lastEngineUp != engineUp {
		up := engineUp
		s.engineWatcher.lastEngineUp = &up
		if !engineUp {
			s.engineWatcher.cursor = 0
			s.engineWatcher.anchored = false
			s.engineWatcher.needsRecoveryResync = true
		}
		s.Realtime.PublishToAllUsers(realtime.Message{
			Type: realtime.TypeEngineStatus,
			Payload: realtime.EngineStatusPayload{
				EngineRunning: &up,
			},
		})
	}

	if !engineUp {
		return nil
	}

	since := s.engineWatcher.cursor
	isAnchor := !s.engineWatcher.anchored
	if isAnchor {
		since = -1
	}
	events, nextCursor, err := s.Engine.PollEvents(ctx, since, timeout)
	if err != nil {
		// Reset anchor on poll failure so a fast Syncthing restart that resets
		// subscription-local event IDs cannot stall subsequent polls.
		s.engineWatcher.cursor = 0
		s.engineWatcher.anchored = false
		s.engineWatcher.needsRecoveryResync = true
		return err
	}

	if len(events) > 0 {
		if handleErr := s.HandleEngineEvents(ctx, events); handleErr != nil {
			return handleErr
		}
	}
	s.engineWatcher.cursor = nextCursor
	s.engineWatcher.anchored = true
	s.engineWatcher.everAnchored = true
	if isAnchor && s.engineWatcher.needsRecoveryResync {
		s.engineWatcher.needsRecoveryResync = false
		if s.Box != nil {
			s.Box.InvalidateAllStats()
		}
		s.Realtime.RequestResyncAll()
	}
	return nil
}

// HandleEngineEvents translates normalized SyncEngine events into realtime hub broadcasts.
func (s *Services) HandleEngineEvents(ctx context.Context, events []engine.Event) error {
	if s == nil || s.Realtime == nil || len(events) == 0 {
		return nil
	}

	type folderBatch struct {
		paths       []string
		seenPaths   map[string]struct{}
		conflictRel []string
		hasConflict bool
		hasVersions bool
		action      string
	}
	byFolder := make(map[int64]*folderBatch)

	for _, ev := range events {
		switch ev.Kind {
		case engine.EventFilesChanged:
			folderID, ok := accounts.ParseFolderKey(ev.FolderID)
			if !ok {
				continue
			}
			batch := byFolder[folderID]
			if batch == nil {
				batch = &folderBatch{action: ev.Action, seenPaths: make(map[string]struct{})}
				byFolder[folderID] = batch
			} else if ev.Action != "" && batch.action != ev.Action {
				batch.action = "changed"
			}
			for _, p := range ev.Paths {
				cleaned := storage.CleanExact(p)
				if cleaned == "" {
					continue
				}
				if strings.HasPrefix(cleaned, ".stversions/") || cleaned == ".stversions" {
					batch.hasVersions = true
					continue
				}
				if strings.Contains(cleaned, ".sync-conflict-") {
					batch.hasConflict = true
					batch.conflictRel = append(batch.conflictRel, cleaned)
					continue
				}
				if storage.HasHiddenPart(cleaned) {
					continue
				}
				if _, dup := batch.seenPaths[cleaned]; !dup {
					batch.seenPaths[cleaned] = struct{}{}
					batch.paths = append(batch.paths, cleaned)
				}
				if ev.Action == "removed" || ev.Action == "changed" {
					batch.hasVersions = true
				}
			}

		case engine.EventDeviceConnected, engine.EventDeviceDisconnected:
			device, err := model.Query[models.Device]().
				WhereEq("engine_device_id", ev.DeviceID).
				First(ctx)
			if err != nil {
				continue
			}
			s.PublishDeviceUpsert(device, ev.Kind == engine.EventDeviceConnected, "")
		}
	}

	var firstErr error
	for folderID, batch := range byFolder {
		folder, err := model.Query[models.Folder]().
			WhereEq("id", folderID).
			WhereNull("deleted_at").
			First(ctx)
		if err != nil {
			if _, notFound := errors.AsType[*db.NotFoundError](err); !notFound && firstErr == nil {
				firstErr = err
			}
			continue
		}
		if root, err := s.Box.FolderRoot(folder.DiskPath); err == nil {
			// Invalidate individual changed paths rather than root so an already-counted
			// folderTree stays cached and PublishFolderFilesChanged emits updated sizes.
			absPaths := make([]string, 0, len(batch.paths)+len(batch.conflictRel))
			for _, p := range batch.paths {
				absPaths = append(absPaths, filepath.Join(root, filepath.FromSlash(p)))
			}
			for _, p := range batch.conflictRel {
				absPaths = append(absPaths, filepath.Join(root, filepath.FromSlash(p)))
			}
			if len(absPaths) > 0 {
				s.Box.InvalidateSize(absPaths...)
			}
		}
		if len(batch.paths) > 0 {
			var summary *realtime.ChangeSummary
			if len(batch.paths) == 1 {
				action := batch.action
				if action == "" {
					action = "changed"
				}
				summary = &realtime.ChangeSummary{
					Action: action,
					Count:  1,
					Name:   path.Base(batch.paths[0]),
				}
			} else {
				summary = &realtime.ChangeSummary{
					Action: "changed",
					Count:  len(batch.paths),
				}
			}
			s.PublishFolderFilesChanged(ctx, folder, "", batch.paths, nil, nil, summary)
		}
		if batch.hasConflict {
			s.PublishConflictsChanged(ctx, folder, "")
		}
		if batch.hasVersions {
			s.PublishVersionsAndSyncedTrash(ctx, folder, "")
		}
	}
	return firstErr
}

func (s *Services) folderCardForUser(ctx context.Context, userID int64, folder models.Folder) (realtime.FolderCardPayload, bool) {
	user, err := model.Query[models.User]().Find(ctx, userID)
	if err != nil || user.IsBlocked() {
		return realtime.FolderCardPayload{}, false
	}
	access, err := accounts.FindAccessibleFolder(ctx, &user, folder.ID)
	if err != nil {
		return realtime.FolderCardPayload{}, false
	}
	mine := access.Folder.OwnerID != nil && *access.Folder.OwnerID == user.ID
	return realtime.FolderCardPayload{
		ID:       access.Folder.ID,
		Name:     access.Folder.Name,
		Kind:     access.Folder.Kind,
		Role:     access.Role,
		Mine:     mine,
		CanTrash: mine || (user.IsOwner() && access.Folder.Kind == models.FolderKindShared),
	}, true
}

func (s *Services) countUserConflicts(ctx context.Context, userID int64) int {
	user, err := model.Query[models.User]().Find(ctx, userID)
	if err != nil || user.IsBlocked() {
		return 0
	}
	accessible, err := accounts.ListAccessibleFolders(ctx, &user)
	if err != nil {
		return 0
	}
	total := 0
	for _, a := range accessible {
		if !a.CanEdit() {
			continue
		}
		root, err := s.Box.FolderRoot(a.Folder.DiskPath)
		if err != nil {
			continue
		}
		if list, err := storage.ListConflicts(root); err == nil {
			total += len(list)
		}
	}
	return total
}

func (s *Services) revokeSharesForFolder(ctx context.Context, folderID int64, reason string) {
	shares, err := model.Query[models.Share]().WhereEq("folder_id", folderID).Get(ctx)
	if err != nil {
		return
	}
	for _, sh := range shares {
		s.Realtime.RevokeShare(sh.ID, reason)
	}
}

func (s *Services) revokeSharesForMaker(ctx context.Context, folderID, makerID int64, mode, reason string) {
	q := model.Query[models.Share]().
		WhereEq("folder_id", folderID).
		WhereEq("created_by", makerID)
	if mode != "" {
		q = q.WhereEq("mode", mode)
	}
	shares, err := q.Get(ctx)
	if err != nil {
		return
	}
	for _, sh := range shares {
		s.Realtime.RevokeShare(sh.ID, reason)
	}
}

func parentRel(rel string) string {
	rel = storage.CleanExact(rel)
	if rel == "" {
		return ""
	}
	dir := path.Dir(rel)
	if dir == "." || dir == "/" {
		return ""
	}
	return dir
}

func relToShareRoot(p, sharePrefix string) (string, bool) {
	p = storage.CleanExact(p)
	if p == "" {
		return "", false
	}
	if sharePrefix == "" {
		return p, true
	}
	rest, ok := strings.CutPrefix(p, sharePrefix+"/")
	if !ok || rest == "" {
		return "", false
	}
	return rest, true
}

func isPathRemovedOrAncestor(target string, removed []string) bool {
	for _, r := range removed {
		if r == target || strings.HasPrefix(target, r+"/") {
			return true
		}
	}
	return false
}

func inferSummary(upserts []storage.Entry, removed []string, renames []realtime.RenameDelta) *realtime.ChangeSummary {
	if len(renames) == 1 && len(upserts) <= 1 && len(removed) <= 1 {
		return &realtime.ChangeSummary{
			Action: "renamed",
			Count:  1,
			Name:   path.Base(renames[0].From),
			ToName: path.Base(renames[0].To),
		}
	}
	total := len(upserts) + len(removed)
	if total == 0 {
		return nil
	}
	if len(removed) > 0 && len(upserts) == 0 {
		s := &realtime.ChangeSummary{Action: "removed", Count: len(removed)}
		if len(removed) == 1 {
			s.Name = path.Base(removed[0])
		}
		return s
	}
	if len(upserts) > 0 && len(removed) == 0 {
		s := &realtime.ChangeSummary{Action: "changed", Count: len(upserts)}
		if len(upserts) == 1 {
			s.Name = upserts[0].Name
		}
		return s
	}
	return &realtime.ChangeSummary{Action: "changed", Count: total}
}
