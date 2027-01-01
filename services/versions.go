package services

import (
	"context"
	"log/slog"

	"go.laravel.com/inertia"
	"go.laravel.com/model"

	"app/internal/storage"
	"app/models"
)

// FolderVersions holds the copies that Syncthing kept of one folder's files.
type FolderVersions struct {
	Folder  models.Folder
	Deleted []storage.VersionEntry // the newest copy of each file that was deleted on a synced Mac
	Earlier []storage.VersionEntry // all other copies
}

// TrashedPaths returns what is in Trash from one folder.
func TrashedPaths(ctx context.Context, folderID int64) ([]storage.TrashedPath, error) {
	trashed, err := trashedPaths(ctx, []int64{folderID})

	return trashed[folderID], err
}

func trashedPaths(ctx context.Context, folderIDs []int64) (map[int64][]storage.TrashedPath, error) {
	trashed := make(map[int64][]storage.TrashedPath)
	if len(folderIDs) == 0 {
		return trashed, nil
	}
	items, err := model.Query[models.TrashItem]().WhereIn("folder_id", folderIDs).Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		trashed[item.FolderID] = append(trashed[item.FolderID], storage.TrashedPath{Path: item.OriginalPath, At: item.DeletedAt})
	}

	return trashed, nil
}

// VersionsProp returns a prop made from the copies in the given folders. It's loaded as StatsProp is, since the stats
// tell a deleted file from one that was moved.
func (s *Services) VersionsProp[T any](ctx context.Context, folders []models.Folder, build func([]FolderVersions) T) (*inertia.Prop, error) {
	ids := make([]int64, 0, len(folders))
	roots := make([]string, 0, len(folders))
	for _, f := range folders {
		root, err := s.Box.FolderRoot(f.DiskPath)
		if err != nil {
			return nil, err
		}
		ids = append(ids, f.ID)
		roots = append(roots, root)
	}

	trashed, err := trashedPaths(ctx, ids)
	if err != nil {
		return nil, err
	}

	return s.StatsProp(roots, func(counted map[string]storage.FolderStats) T {
		all := make([]FolderVersions, 0, len(folders))
		for i, f := range folders {
			deleted, earlier, err := storage.SplitVersions(roots[i], counted[roots[i]], trashed[f.ID])
			if err != nil {
				slog.WarnContext(ctx, "The earlier copies in a folder could not be read.", "folder", f.ID, "error", err)
				continue
			}
			all = append(all, FolderVersions{Folder: f, Deleted: deleted, Earlier: earlier})
		}

		return build(all)
	}), nil
}
