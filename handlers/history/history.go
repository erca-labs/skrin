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

	box := services.From(r).Box
	views := make([]versionView, 0)
	for _, a := range accessible {
		if !a.CanEdit() {
			continue
		}
		root, err := box.FolderRoot(a.Folder.DiskPath)
		if err != nil {
			continue
		}
		entries, err := storage.ListVersions(root)
		if err != nil {
			return web.Fail(err)
		}
		for _, e := range entries {
			views = append(views, versionView{
				FolderID:     a.Folder.ID,
				FolderName:   a.Folder.Name,
				VersionPath:  e.VersionPath,
				OriginalPath: e.OriginalPath,
				Name:         e.Name,
				Size:         e.Size,
				SavedAt:      e.SavedAt.UTC().Format("2006-01-02T15:04:05Z"),
			})
		}
	}

	notice, _ := r.Session().Value[string]("notice")
	if notice != "" {
		r.Session().Forget("notice")
	}

	return inertia.Render("History", inertia.Props{
		"user":     current,
		"versions": views,
		"notice":   notice,
	})
}

// Versions lists the previous copies of one file, for its panel on the folder page.
func Versions(r *web.Request) *web.Response {
	root, res := loadRoot(r)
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
	root, res := loadRoot(r)
	if res != nil {
		return "", res
	}

	input, err := r.Validate[restoreForm]()
	if err != nil {
		return "", web.Fail(err)
	}

	restored, err := services.From(r).Box.RestoreVersion(root, input.VersionPath)
	if err != nil {
		if errors.Is(err, storage.ErrInvalidPath) || os.IsNotExist(err) {
			return "", web.Abort(http.StatusNotFound)
		}

		return "", web.Fail(err)
	}

	return restored, nil
}

// loadRoot finds the folder in the address and where it is on disk. Only its editors see earlier versions.
func loadRoot(r *web.Request) (string, *web.Response) {
	folderID, err := r.PathInt("folder")
	if err != nil {
		return "", web.Abort(http.StatusNotFound)
	}
	access, err := accounts.FindAccessibleFolder(r, models.CurrentUser(r), folderID)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return "", web.Abort(http.StatusNotFound)
		}
		if errors.Is(err, accounts.ErrForbidden) {
			return "", web.Abort(http.StatusForbidden)
		}

		return "", web.Fail(err)
	}
	if !access.CanEdit() {
		return "", web.Abort(http.StatusForbidden)
	}

	root, err := services.From(r).Box.FolderRoot(access.Folder.DiskPath)
	if err != nil {
		return "", web.Fail(err)
	}

	return root, nil
}
