// Package history lists and restores previous file versions from Syncthing's .stversions directories.
package history

import (
	"errors"
	"net/http"
	"os"
	"path"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/accounts"
	"app/internal/realtime"
	"app/internal/storage"
	"app/models"
	"app/services"
)

type restoreForm struct {
	VersionPath string `json:"version_path"`
}

func (f *restoreForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.VersionPath, rule.Required),
	)
}

type versionView struct {
	FolderID     int64  `json:"folder_id"`
	FolderName   string `json:"folder_name"`
	VersionPath  string `json:"version_path"`
	OriginalPath string `json:"original_path"`
	Name         string `json:"name"`
	Size         int64  `json:"size"`
	SavedAt      string `json:"saved_at"`
}

func Index(r *web.Request) *web.Response {
	current := models.CurrentUser(r)
	accessible, err := accounts.ListAccessibleFolders(r, current)
	if err != nil {
		return web.Fail(err)
	}

	folders := make([]models.Folder, 0, len(accessible))
	for _, a := range accessible {
		if a.CanEdit() {
			folders = append(folders, a.Folder)
		}
	}
	versions, err := services.From(r).VersionsProp(r, folders, func(all []services.FolderVersions) []versionView {
		views := make([]versionView, 0)
		for _, f := range all {
			for _, e := range f.Earlier {
				views = append(views, versionView{
					FolderID:     f.Folder.ID,
					FolderName:   f.Folder.Name,
					VersionPath:  e.VersionPath,
					OriginalPath: e.OriginalPath,
					Name:         e.Name,
					Size:         e.Size,
					SavedAt:      e.SavedAt.UTC().Format("2006-01-02T15:04:05Z"),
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

	return inertia.Render("History", inertia.Props{
		"user":     current,
		"versions": versions,
		"notice":   notice,
	})
}

// Versions lists the previous copies of one file, for its panel on the folder page.
func Versions(r *web.Request) *web.Response {
	_, root, res := loadFolder(r)
	if res != nil {
		return res
	}

	entries, err := services.From(r).Box.FileVersions(root, r.URL.Query().Get("path"))
	if err != nil {
		if errors.Is(err, storage.ErrInvalidPath) {
			return web.Abort(http.StatusNotFound)
		}

		return web.Fail(err)
	}

	return web.JSON(map[string]any{"versions": entries})
}

// RestoreVersion does what Restore does, and answers with where the copy went instead of opening another page.
func RestoreVersion(r *web.Request) *web.Response {
	restored, res := restore(r)
	if res != nil {
		return res
	}

	return web.JSON(map[string]string{"path": restored, "name": path.Base(restored)})
}

func Restore(r *web.Request) *web.Response {
	restored, res := restore(r)
	if res != nil {
		return res
	}

	r.Session().Flash("notice", "Restored version to "+restored+".")

	return web.RedirectRoute("history")
}

// restore copies the chosen version back beside the file and returns its path, or the response to stop with.
func restore(r *web.Request) (string, *web.Response) {
	folder, root, res := loadFolder(r)
	if res != nil {
		return "", res
	}

	input, err := r.Validate[restoreForm]()
	if err != nil {
		return "", web.Fail(err)
	}

	svc := services.From(r)
	restored, err := svc.Box.RestoreVersion(root, input.VersionPath)
	if err != nil {
		if errors.Is(err, storage.ErrInvalidPath) || os.IsNotExist(err) {
			return "", web.Abort(http.StatusNotFound)
		}

		return "", web.Fail(err)
	}

	svc.PublishFolderFilesChanged(r, folder, services.OriginFromRequest(r), []string{restored}, nil, nil, &realtime.ChangeSummary{
		Action: "added",
		Count:  1,
		Name:   path.Base(restored),
	})

	return restored, nil
}

// loadFolder finds the folder in the address and where it is on disk. Only its editors see earlier versions.
func loadFolder(r *web.Request) (models.Folder, string, *web.Response) {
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
