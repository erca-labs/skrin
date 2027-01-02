// Package conflicts lists Syncthing conflict copies and lets editors resolve them safely.
package conflicts

import (
	"errors"
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/accounts"
	"app/internal/storage"
	"app/models"
	"app/services"
)

type resolveForm struct {
	ConflictPath string `json:"conflict_path"`
	Choice       string `json:"choice"`
}

func (f *resolveForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ConflictPath, rule.Required),
		rule.Field(&f.Choice, rule.Required, rule.In(
			storage.ConflictKeepOriginal,
			storage.ConflictKeepConflict,
			storage.ConflictKeepBoth,
		)),
	)
}

type conflictView struct {
	FolderID         int64  `json:"folder_id"`
	FolderName       string `json:"folder_name"`
	ConflictPath     string `json:"conflict_path"`
	OriginalPath     string `json:"original_path"`
	Name             string `json:"name"`
	ConflictSize     int64  `json:"conflict_size"`
	OriginalSize     int64  `json:"original_size"`
	OriginalExists   bool   `json:"original_exists"`
	ConflictModified string `json:"conflict_modified"`
	OriginalModified string `json:"original_modified"`
	CreatedLabel     string `json:"created_label"`
}

func Index(r *web.Request) *web.Response {
	current := models.CurrentUser(r)
	accessible, err := accounts.ListAccessibleFolders(r, current)
	if err != nil {
		return web.Fail(err)
	}

	box := services.From(r).Box
	views := make([]conflictView, 0)
	for _, a := range accessible {
		if !a.CanEdit() {
			continue
		}
		root, err := box.FolderRoot(a.Folder.DiskPath)
		if err != nil {
			continue
		}
		entries, err := storage.ListConflicts(root)
		if err != nil {
			return web.Fail(err)
		}
		for _, c := range entries {
			origMod := ""
			if c.OriginalExists {
				origMod = c.OriginalModified.UTC().Format("2006-01-02T15:04:05Z")
			}
			views = append(views, conflictView{
				FolderID:         a.Folder.ID,
				FolderName:       a.Folder.Name,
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
	}

	notice, _ := r.Session().Value[string]("notice")
	if notice != "" {
		r.Session().Forget("notice")
	}

	return inertia.Render("Conflicts", inertia.Props{
		"user":      current,
		"conflicts": views,
		"notice":    notice,
	})
}

func Resolve(r *web.Request) *web.Response {
	folderID, err := r.PathInt("folder")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	access, err := accounts.FindAccessibleFolder(r, models.CurrentUser(r), folderID)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return web.Abort(http.StatusNotFound)
		}
		if errors.Is(err, accounts.ErrForbidden) {
			return web.Abort(http.StatusForbidden)
		}

		return web.Fail(err)
	}
	if !access.CanEdit() {
		return web.Abort(http.StatusForbidden)
	}

	input, err := r.Validate[resolveForm]()
	if err != nil {
		return web.Fail(err)
	}

	box := services.From(r).Box
	root, err := box.FolderRoot(access.Folder.DiskPath)
	if err != nil {
		return web.Fail(err)
	}

	trashedKey, trashedOrig, trashedName, trashedSize, err := box.ResolveConflict(root, input.ConflictPath, input.Choice)
	if err != nil {
		if errors.Is(err, storage.ErrInvalidPath) {
			return web.Abort(http.StatusNotFound)
		}

		return web.Fail(err)
	}

	svc := services.From(r)
	origin := services.OriginFromRequest(r)
	if trashedKey != "" {
		item := models.TrashItem{
			FolderID:     access.Folder.ID,
			DeletedBy:    models.CurrentUser(r).ID,
			OriginalPath: trashedOrig,
			Name:         trashedName,
			Kind:         models.EntryKindFile,
			Size:         trashedSize,
			TrashKey:     trashedKey,
			DeletedAt:    date.Now(r),
		}
		if err := model.Create(r, &item); err != nil {
			return web.Fail(err)
		}
		svc.PublishTrashItemAdded(r, access.Folder, item, origin)
	}
	if trashedOrig != "" {
		svc.PublishFolderFilesChanged(r, access.Folder, origin, []string{trashedOrig}, nil, nil, nil)
	}
	svc.PublishConflictsChanged(r, access.Folder, origin)

	message := "Conflict resolved. Discarded copy moved to Trash."
	if input.Choice == storage.ConflictKeepBoth {
		message = "Kept both versions side by side."
	}
	r.Session().Flash("notice", message)

	return web.RedirectRoute("conflicts")
}
