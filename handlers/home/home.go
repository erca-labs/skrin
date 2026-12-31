package home

import (
	"maps"
	"slices"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/accounts"
	"app/internal/storage"
	"app/models"
	"app/services"
)

type folderCard struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	Role string `json:"role"`
	// Mine is whether the user made the folder. Only they find it in their Trash.
	Mine     bool `json:"mine"`
	CanTrash bool `json:"can_trash"`
}

type folderStats struct {
	Sizes          map[int64]int64 `json:"sizes"`
	Storage        storageSummary  `json:"storage"`
	ConflictsCount int             `json:"conflicts_count"`
}

type storageSummary struct {
	TotalBytes     int64 `json:"total_bytes"`
	DiskFreeBytes  int64 `json:"disk_free_bytes,omitempty"`
	DiskTotalBytes int64 `json:"disk_total_bytes,omitempty"`
}

func Index(r *web.Request) *web.Response {
	current := models.CurrentUser(r)

	accessible, err := accounts.ListAccessibleFolders(r, current)
	if err != nil {
		return web.Fail(err)
	}

	svc := services.From(r)
	cards := make([]folderCard, 0, len(accessible))
	folderRoots := make(map[int64]string, len(accessible))
	for _, a := range accessible {
		mine := a.Folder.OwnerID != nil && *a.Folder.OwnerID == current.ID
		cards = append(cards, folderCard{
			ID:   a.Folder.ID,
			Name: a.Folder.Name,
			Kind: a.Folder.Kind,
			Role: a.Role,
			Mine: mine,
			// The same as accounts.CanManageFolder: every shared folder here is one the user is in.
			CanTrash: mine || (current.IsOwner() && a.Folder.Kind == models.FolderKindShared),
		})
		if root, err := svc.Box.FolderRoot(a.Folder.DiskPath); err == nil {
			folderRoots[a.Folder.ID] = root
		}
	}

	roots := slices.Collect(maps.Values(folderRoots))
	notice, _ := r.Session().Pull[string]("notice")
	noticeInTrash, _ := r.Session().Pull[bool]("notice_in_trash")

	return inertia.Render("Home", inertia.Props{
		"user":          current,
		"folders":       cards,
		"engineRunning": svc.Engine.Ping(r),
		"notice":        notice,
		"noticeInTrash": noticeInTrash,
		"stats": svc.StatsProp(roots, func(counted map[string]storage.FolderStats) folderStats {
			stats := folderStats{Sizes: make(map[int64]int64, len(accessible))}
			for _, a := range accessible {
				folder := counted[folderRoots[a.Folder.ID]]
				size := folder.Bytes()
				stats.Sizes[a.Folder.ID] = size
				if a.CanEdit() {
					stats.ConflictsCount += folder.Conflicts()
				}
				stats.Storage.TotalBytes += size
			}
			if disk, ok := svc.Box.DiskUsage(); ok {
				stats.Storage.DiskFreeBytes = disk.FreeBytes
				stats.Storage.DiskTotalBytes = disk.TotalBytes
			}

			return stats
		}),
	})
}
