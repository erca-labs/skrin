// Package trash lists, restores, and permanently removes soft-deleted items.
package trash

import (
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/accounts"
	"app/internal/realtime"
	"app/internal/storage"
	"app/models"
	"app/services"
)

type trashView struct {
	ID           int64  `json:"id"`
	FolderID     int64  `json:"folder_id"`
	FolderName   string `json:"folder_name"`
	Name         string `json:"name"`
	OriginalPath string `json:"original_path"`
	Kind         string `json:"kind"`
	Size         int64  `json:"size"`
	DeletedAt    string `json:"deleted_at"`
}

// syncedView is a file that was deleted on a synced Mac. It has no record of its own, only the copies Syncthing kept.
type syncedView struct {
	FolderID     int64  `json:"folder_id"`
	FolderName   string `json:"folder_name"`
	Name         string `json:"name"`
	OriginalPath string `json:"original_path"`
	Kind         string `json:"kind"`
	Size         int64  `json:"size"`
	DeletedAt    string `json:"deleted_at"`
}

type trashFolderView struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	DeletedAt string `json:"deleted_at"`
}

type sizesView struct {
	Total   int64           `json:"total"`
	Folders map[int64]int64 `json:"folders"`
}

func Index(r *web.Request) *web.Response {
	current := models.CurrentUser(r)

	accessible, err := accounts.ListAccessibleFolders(r, current)
	if err != nil {
		return web.Fail(err)
	}

	editable := make([]models.Folder, 0, len(accessible))
	editableIDs := make([]int64, 0, len(accessible))
	folderNames := make(map[int64]string, len(accessible))
	for _, a := range accessible {
		if a.CanEdit() {
			editable = append(editable, a.Folder)
			editableIDs = append(editableIDs, a.Folder.ID)
			folderNames[a.Folder.ID] = a.Folder.Name
		}
	}

	views := make([]trashView, 0)
	if len(editableIDs) > 0 {
		items, err := model.Query[models.TrashItem]().
			WhereIn("folder_id", editableIDs).
			OrderByDesc("id").
			Get(r)
		if err != nil {
			return web.Fail(err)
		}

		for _, item := range items {
			views = append(views, trashView{
				ID:           item.ID,
				FolderID:     item.FolderID,
				FolderName:   folderNames[item.FolderID],
				Name:         item.Name,
				OriginalPath: item.OriginalPath,
				Kind:         item.Kind,
				Size:         item.Size,
				DeletedAt:    item.DeletedAt.UTC().Format("2006-01-02T15:04:05Z"),
			})
		}
	}

	trashedFolders, err := model.Query[models.Folder]().
		WhereEq("owner_id", current.ID).
		WhereNotNull("deleted_at").
		OrderByDesc("deleted_at").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}
	deletedFolderViews := make([]trashFolderView, 0, len(trashedFolders))
	svc := services.From(r)
	roots := make(map[int64]string, len(trashedFolders))
	var itemBytes int64
	for _, item := range views {
		itemBytes += item.Size
	}
	for _, f := range trashedFolders {
		deletedAt := ""
		if f.DeletedAt != nil {
			deletedAt = f.DeletedAt.UTC().Format("2006-01-02T15:04:05Z")
		}
		if root, err := svc.Box.FolderRoot(f.DiskPath); err == nil {
			roots[f.ID] = root
		}
		deletedFolderViews = append(deletedFolderViews, trashFolderView{
			ID:        f.ID,
			Name:      f.Name,
			Kind:      f.Kind,
			DeletedAt: deletedAt,
		})
	}

	synced, err := svc.VersionsProp(r, editable, func(all []services.FolderVersions) []syncedView {
		views := make([]syncedView, 0)
		for _, f := range all {
			for _, e := range f.Deleted {
				views = append(views, syncedView{
					FolderID:     f.Folder.ID,
					FolderName:   f.Folder.Name,
					Name:         e.Name,
					OriginalPath: e.OriginalPath,
					Kind:         models.EntryKindFile,
					Size:         e.Size,
					DeletedAt:    e.SavedAt.UTC().Format("2006-01-02T15:04:05Z"),
				})
			}
		}

		return views
	})
	if err != nil {
		return web.Fail(err)
	}

	notice, _ := r.Session().Value[string]("notice")
	if notice != "" {
		r.Session().Forget("notice")
	}

	return inertia.Render("Trash", inertia.Props{
		"user":           current,
		"items":          views,
		"syncedItems":    synced,
		"deletedFolders": deletedFolderViews,
		"sizes": svc.StatsProp(slices.Collect(maps.Values(roots)), func(counted map[string]storage.FolderStats) sizesView {
			sizes := sizesView{Total: itemBytes, Folders: make(map[int64]int64, len(roots))}
			for id, root := range roots {
				size := counted[root].Bytes()
				sizes.Folders[id] = size
				sizes.Total += size
			}

			return sizes
		}),
		"notice": notice,
	})
}

func RestoreFolder(r *web.Request) *web.Response {
	folder, ok, res := loadTrashedFolder(r)
	if !ok {
		return res
	}

	if err := model.Update(r, &folder, db.Values{"deleted_at": nil}); err != nil {
		return web.Fail(err)
	}

	svc := services.From(r)
	if err := accounts.SyncFolderState(r, svc.Box, svc.Engine, folder.ID); err != nil {
		svc.MarkSyncDirty()
		if !errors.Is(err, accounts.ErrEngineUnavailable) {
			slog.WarnContext(r, "syncthing could not restore a folder", "folder", accounts.FolderKey(folder.ID), "error", err)
		}
	}
	folder.DeletedAt = nil
	svc.PublishFolderRestored(r, folder, services.OriginFromRequest(r))

	r.Session().Flash("notice", "Restored folder "+folder.Name+".")

	return web.RedirectRoute("trash")
}

func DestroyFolder(r *web.Request) *web.Response {
	folder, ok, res := loadTrashedFolder(r)
	if !ok {
		return res
	}

	svc := services.From(r)
	if svc.Engine.Ping(r) {
		if err := svc.Engine.RemoveFolder(r, accounts.FolderKey(folder.ID)); err != nil {
			svc.MarkSyncDirty()
			return web.Fail(err)
		}
	} else {
		svc.MarkSyncDirty()
	}

	box := svc.Box
	root, err := box.FolderRoot(folder.DiskPath)
	if err == nil {
		base := filepath.Clean(box.Root()) + string(os.PathSeparator)
		clean := filepath.Clean(root)
		if strings.HasPrefix(clean, base) {
			if err := os.RemoveAll(clean); err != nil {
				return web.Fail(err)
			}
			box.InvalidateSize(clean)
		}
	}

	if err := model.Delete(r, &folder); err != nil {
		return web.Fail(err)
	}
	if folder.OwnerID != nil {
		svc.PublishTrashFolderDestroyed(*folder.OwnerID, folder.ID, services.OriginFromRequest(r))
	}

	return web.RedirectRoute("trash")
}

func loadTrashedFolder(r *web.Request) (models.Folder, bool, *web.Response) {
	current := models.CurrentUser(r)
	id, err := r.PathInt("folder")
	if err != nil {
		return models.Folder{}, false, web.Abort(http.StatusNotFound)
	}

	folder, err := model.Query[models.Folder]().
		WhereEq("id", id).
		WhereNotNull("deleted_at").
		First(r)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return models.Folder{}, false, web.Abort(http.StatusNotFound)
		}

		return models.Folder{}, false, web.Fail(err)
	}

	if folder.OwnerID == nil || *folder.OwnerID != current.ID {
		return models.Folder{}, false, web.Abort(http.StatusForbidden)
	}

	return folder, true, nil
}

func Restore(r *web.Request) *web.Response {
	item, folder, ok, res := loadEditableItem(r)
	if !ok {
		return res
	}

	box := services.From(r).Box
	root, err := box.FolderRoot(folder.DiskPath)
	if err != nil {
		return web.Fail(err)
	}

	restoredRel, err := box.RestoreFromTrash(root, item.TrashKey, item.OriginalPath)
	if err != nil {
		return web.Fail(err)
	}

	if err := model.Delete(r, &item); err != nil {
		return web.Fail(err)
	}

	svc := services.From(r)
	origin := services.OriginFromRequest(r)
	svc.PublishFolderFilesChanged(r, folder, origin, []string{restoredRel}, nil, nil, &realtime.ChangeSummary{
		Action: "added",
		Count:  1,
		Name:   path.Base(restoredRel),
	})
	svc.PublishTrashItemRemoved(r, folder, item.ID, origin)

	r.Session().Flash("notice", "Restored to "+restoredRel+".")

	return web.RedirectRoute("trash")
}

func Destroy(r *web.Request) *web.Response {
	item, folder, ok, res := loadEditableItem(r)
	if !ok {
		return res
	}

	box := services.From(r).Box
	root, err := box.FolderRoot(folder.DiskPath)
	if err != nil {
		return web.Fail(err)
	}
	// Otherwise a file that was changed on a Mac before would come back to Trash as its earlier copy. The item stays
	// until they are gone.
	if err := box.DeleteVersionsInTrash(root, storage.TrashedPath{Path: item.OriginalPath, At: item.DeletedAt}); err != nil {
		return web.Fail(err)
	}
	if err := box.DeleteTrashed(item.TrashKey); err != nil {
		return web.Fail(err)
	}

	if err := model.Delete(r, &item); err != nil {
		return web.Fail(err)
	}
	services.From(r).PublishTrashItemRemoved(r, folder, item.ID, services.OriginFromRequest(r))

	return web.RedirectRoute("trash")
}

// RestoreSynced brings back a file that was deleted on a synced Mac.
func RestoreSynced(r *web.Request) *web.Response {
	folder, root, res := loadSyncedFolder(r)
	if res != nil {
		return res
	}

	origPath := syncedPath(r)
	svc := services.From(r)
	restored, err := svc.Box.RestoreDeleted(root, origPath)
	if err != nil {
		if errors.Is(err, storage.ErrInvalidPath) || errors.Is(err, fs.ErrNotExist) {
			return web.Abort(http.StatusNotFound)
		}

		return web.Fail(err)
	}

	origin := services.OriginFromRequest(r)
	svc.PublishFolderFilesChanged(r, folder, origin, []string{restored}, nil, nil, &realtime.ChangeSummary{
		Action: "added",
		Count:  1,
		Name:   path.Base(restored),
	})
	svc.PublishSyncedTrashRemoved(r, folder, origPath, origin)
	svc.PublishVersionsAndSyncedTrash(r, folder, origin)

	r.Session().Flash("notice", "Restored to "+restored+".")

	return web.RedirectRoute("trash")
}

// DestroySynced deletes every copy of a file that was deleted on a synced Mac.
func DestroySynced(r *web.Request) *web.Response {
	folder, root, res := loadSyncedFolder(r)
	if res != nil {
		return res
	}

	origPath := syncedPath(r)
	svc := services.From(r)
	if err := svc.Box.DeleteVersions(root, origPath); err != nil {
		if errors.Is(err, storage.ErrInvalidPath) {
			return web.Abort(http.StatusNotFound)
		}

		return web.Fail(err)
	}

	origin := services.OriginFromRequest(r)
	svc.PublishSyncedTrashRemoved(r, folder, origPath, origin)
	svc.PublishVersionsAndSyncedTrash(r, folder, origin)

	return web.RedirectRoute("trash")
}

// syncedPath reads the path from the address as it is. Form input loses the spaces around it, and then the path could be
// another file's.
func syncedPath(r *web.Request) string {
	return r.URL.Query().Get("path")
}

// loadSyncedFolder finds the folder in the address and where it is on disk, for its editors only.
func loadSyncedFolder(r *web.Request) (models.Folder, string, *web.Response) {
	folderID, err := r.PathInt("folder")
	if err != nil {
		return models.Folder{}, "", web.Abort(http.StatusNotFound)
	}
	access, err := accounts.FindAccessibleFolder(r, models.CurrentUser(r), folderID)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return models.Folder{}, "", web.Abort(http.StatusNotFound)
		}
		if errors.Is(err, accounts.ErrForbidden) {
			return models.Folder{}, "", web.Abort(http.StatusForbidden)
		}

		return models.Folder{}, "", web.Fail(err)
	}
	if !access.CanEdit() {
		return models.Folder{}, "", web.Abort(http.StatusForbidden)
	}
	root, err := services.From(r).Box.FolderRoot(access.Folder.DiskPath)
	if err != nil {
		return models.Folder{}, "", web.Fail(err)
	}

	return access.Folder, root, nil
}

func loadEditableItem(r *web.Request) (models.TrashItem, models.Folder, bool, *web.Response) {
	id, err := r.PathInt("item")
	if err != nil {
		return models.TrashItem{}, models.Folder{}, false, web.Abort(http.StatusNotFound)
	}

	item, err := model.Query[models.TrashItem]().Find(r, id)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return models.TrashItem{}, models.Folder{}, false, web.Abort(http.StatusNotFound)
		}

		return models.TrashItem{}, models.Folder{}, false, web.Fail(err)
	}

	access, err := accounts.FindAccessibleFolder(r, models.CurrentUser(r), item.FolderID)
	if err != nil {
		if errors.Is(err, accounts.ErrForbidden) {
			return models.TrashItem{}, models.Folder{}, false, web.Abort(http.StatusForbidden)
		}

		return models.TrashItem{}, models.Folder{}, false, web.Fail(err)
	}
	if !access.CanEdit() {
		return models.TrashItem{}, models.Folder{}, false, web.Abort(http.StatusForbidden)
	}

	return item, access.Folder, true, nil
}
