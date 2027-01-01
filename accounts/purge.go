package accounts

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"

	"app/internal/engine"
	"app/internal/storage"
	"app/models"
)

// TrashRetention is how long soft-deleted items and folders remain recoverable.
const TrashRetention = 30 * 24 * time.Hour

// PurgeResult summarizes what PurgeExpiredTrash removed.
type PurgeResult struct {
	Items   int
	Folders int
}

// PurgeExpiredTrash permanently deletes Trash items and soft-deleted folders older than cutoff.
// When eng is reachable, each expired folder is removed from the sync engine before its files are touched.
func PurgeExpiredTrash(ctx context.Context, box *storage.Box, eng engine.SyncEngine, retention time.Duration) (PurgeResult, error) {
	if retention <= 0 {
		retention = TrashRetention
	}
	cutoff := date.Now(ctx).Add(-retention)
	var result PurgeResult

	expiredItems, err := model.Query[models.TrashItem]().
		WhereLt("deleted_at", cutoff).
		Get(ctx)
	if err != nil {
		return result, err
	}
	for i := range expiredItems {
		item := expiredItems[i]
		if box != nil {
			// The item stays until its copies are gone too. One folder that can't be read doesn't stop the rest.
			if err := deleteEarlierCopies(ctx, box, item); err != nil {
				slog.WarnContext(ctx, "The earlier copies of an expired Trash item could not be deleted.", "item", item.ID, "error", err)
				continue
			}
			if err := box.DeleteTrashed(item.TrashKey); err != nil && !os.IsNotExist(err) {
				return result, err
			}
		}
		if err := model.Delete(ctx, &item); err != nil {
			return result, err
		}
		result.Items++
	}

	expiredFolders, err := model.Query[models.Folder]().
		WhereNotNull("deleted_at").
		WhereLt("deleted_at", cutoff).
		Get(ctx)
	if err != nil {
		return result, err
	}
	for i := range expiredFolders {
		folder := expiredFolders[i]
		if err := deleteFolderForGood(ctx, box, eng, &folder); err != nil {
			return result, err
		}
		result.Folders++
	}

	return result, nil
}

// deleteEarlierCopies deletes the copies from before the item was moved to Trash. Without the item they'd look like a
// file that was deleted on a Mac.
func deleteEarlierCopies(ctx context.Context, box *storage.Box, item models.TrashItem) error {
	folders, err := model.Query[models.Folder]().WhereEq("id", item.FolderID).Get(ctx)
	if err != nil || len(folders) == 0 {
		return err
	}
	root, err := box.FolderRoot(folders[0].DiskPath)
	if err != nil {
		return err
	}

	return box.DeleteVersionsInTrash(root, storage.TrashedPath{Path: item.OriginalPath, At: item.DeletedAt})
}

// deleteFolderForGood deletes a top-level folder and everything kept from it:
// its files, what was moved from it to Trash, and its thumbnails. The sync
// engine, when reachable, drops it before its files are touched.
func deleteFolderForGood(ctx context.Context, box *storage.Box, eng engine.SyncEngine, folder *models.Folder) error {
	if eng != nil && eng.Ping(ctx) {
		if err := eng.RemoveFolder(ctx, FolderKey(folder.ID)); err != nil {
			return err
		}
	}
	if box != nil {
		items, err := model.Query[models.TrashItem]().WhereEq("folder_id", folder.ID).Get(ctx)
		if err != nil {
			return err
		}
		for _, item := range items {
			if err := box.DeleteTrashed(item.TrashKey); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		if root, err := box.FolderRoot(folder.DiskPath); err == nil {
			base := filepath.Clean(box.Root()) + string(os.PathSeparator)
			clean := filepath.Clean(root)
			if strings.HasPrefix(clean, base) {
				if err := box.DeleteThumbnails(clean); err != nil {
					return err
				}
				if err := os.RemoveAll(clean); err != nil {
					return err
				}
				box.InvalidateSize(clean)
			}
		}
	}

	return model.Delete(ctx, folder)
}
