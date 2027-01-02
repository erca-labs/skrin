// Package files serves folder browsing, inline safe previews, downloads
// (a directory as a streamed ZIP), directory creation, rename, move, and
// soft-delete to Trash.
package files

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"syscall"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/accounts"
	"app/internal/pictures"
	"app/internal/previews"
	"app/internal/realtime"
	"app/internal/storage"
	"app/internal/zipdownload"
	"app/models"
	"app/services"
)

type crumb struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type sizesView struct {
	Total int64            `json:"total"`
	Dirs  map[string]int64 `json:"dirs"`
}

type mkdirForm struct {
	Dir  string `json:"dir"`
	Name string `json:"name"`
}

func (f *mkdirForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(200)),
	)
}

type renameForm struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

func (f *renameForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Path, rule.Required),
		rule.Field(&f.Name, rule.Required, rule.Max(200)),
	)
}

// Move and Trash take one item as path, or several as paths.
type moveForm struct {
	Path      string   `json:"path"`
	Paths     []string `json:"paths"`
	TargetDir string   `json:"target_dir"`
}

func (f *moveForm) Rules() validation.Rules {
	return validation.For(f, pathRules(&f.Path, &f.Paths)...)
}

type trashForm struct {
	Path  string   `json:"path"`
	Paths []string `json:"paths"`
}

func (f *trashForm) Rules() validation.Rules {
	return validation.For(f, pathRules(&f.Path, &f.Paths)...)
}

func Show(r *web.Request) *web.Response {
	access, ok, res := loadFolder(r, false)
	if !ok {
		return res
	}

	svc := services.From(r)
	box := svc.Box
	root, err := box.FolderRoot(access.Folder.DiskPath)
	if err != nil {
		return web.Fail(err)
	}

	rel := storage.CleanRel(r.URL.Query().Get("path"))
	entries, err := box.List(root, rel)
	if err != nil {
		if errors.Is(err, storage.ErrInvalidPath) || os.IsNotExist(err) {
			return web.Abort(http.StatusNotFound)
		}

		return web.Fail(err)
	}

	notice, _ := r.Session().Value[string]("notice")
	if notice != "" {
		r.Session().Forget("notice")
	}

	inviteURL, _ := r.Session().Value[string]("invite_url")
	if inviteURL != "" {
		r.Session().Forget("invite_url")
	}

	current := models.CurrentUser(r)
	canManage := access.Folder.Kind == models.FolderKindShared &&
		(current.IsOwner() || (access.Folder.OwnerID != nil && *access.Folder.OwnerID == current.ID))

	type memberView struct {
		UserID int64  `json:"user_id"`
		Name   string `json:"name"`
		Email  string `json:"email"`
		Role   string `json:"role"`
	}
	// Members manage people too, so they get names to choose from and no more.
	type userOption struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	var members []memberView
	var allUsers []userOption
	var pendingInvites []models.Invite
	if canManage {
		if users, err := model.Query[models.User]().WhereNull("removed_at").OrderBy("name").Get(r); err == nil {
			byID := make(map[int64]models.User, len(users))
			for _, u := range users {
				byID[u.ID] = u
				allUsers = append(allUsers, userOption{ID: u.ID, Name: u.Name})
			}
			if rows, err := model.Query[models.FolderMember]().WhereEq("folder_id", access.Folder.ID).Get(r); err == nil {
				for _, m := range rows {
					if u, ok := byID[m.UserID]; ok {
						members = append(members, memberView{
							UserID: u.ID,
							Name:   u.Name,
							Email:  u.Email,
							Role:   m.Role,
						})
					}
				}
			}
		}
		if rows, err := model.Query[models.Invite]().
			WhereEq("folder_id", access.Folder.ID).
			WhereNull("accepted_at").
			WhereGt("expires_at", date.Now(r)).
			OrderByDesc("id").
			Get(r); err == nil {
			pendingInvites = rows
		}
	}

	return inertia.Render("Folder", inertia.Props{
		"user":        current,
		"folder":      access.Folder,
		"role":        access.Role,
		"currentPath": rel,
		"breadcrumbs": buildBreadcrumbs(rel),
		"entries":     entries,
		"sizes": svc.StatsProp([]string{root}, func(counted map[string]storage.FolderStats) sizesView {
			total, dirs := counted[root].Sizes(rel)

			return sizesView{Total: total, Dirs: dirs}
		}),
		"notice":           notice,
		"publicShares":     svc.PublicShares,
		"canManageMembers": canManage,
		"members":          members,
		"allUsers":         allUsers,
		"pendingInvites":   pendingInvites,
		"inviteUrl":        inviteURL,
	})
}

func Download(r *web.Request) *web.Response {
	return serveEntry(r, false)
}

func Preview(r *web.Request) *web.Response {
	return serveEntry(r, true)
}

func Search(r *web.Request) *web.Response {
	access, ok, res := loadFolder(r, false)
	if !ok {
		return res
	}

	q := r.URL.Query().Get("q")
	box := services.From(r).Box
	root, err := box.FolderRoot(access.Folder.DiskPath)
	if err != nil {
		return web.Fail(err)
	}

	entries, err := box.Search(root, q)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"entries": entries})
}

func Thumb(r *web.Request) *web.Response {
	access, ok, res := loadFolder(r, false)
	if !ok {
		return res
	}

	rel := storage.CleanRel(r.URL.Query().Get("path"))
	if rel == "" || storage.HasHiddenPart(rel) || storage.PreviewKind(rel) != "image" {
		return web.Abort(http.StatusNotFound)
	}

	box := services.From(r).Box
	root, err := box.FolderRoot(access.Folder.DiskPath)
	if err != nil {
		return web.Fail(err)
	}

	thumbPath, err := box.Thumbnail(r, root, rel)
	if err != nil {
		if src, resolveErr := box.Resolve(root, rel); resolveErr == nil {
			if info, statErr := os.Lstat(src); statErr == nil && pictures.ShowOriginal(err, rel, info.Size()) {
				return serveEntry(r, true)
			}
		}

		return web.Abort(http.StatusNotFound)
	}

	return pictureResponse(thumbPath)
}

// pictureResponse serves a JPEG made by package pictures.
func pictureResponse(path string) *web.Response {
	out := web.File(path)
	out.Header.Set("Content-Type", "image/jpeg")
	out.Header.Set("X-Content-Type-Options", "nosniff")
	out.Header.Set("Cache-Control", "private, max-age=86400")

	return out
}

func serveEntry(r *web.Request, inline bool) *web.Response {
	access, ok, res := loadFolder(r, false)
	if !ok {
		return res
	}

	box := services.From(r).Box
	root, err := box.FolderRoot(access.Folder.DiskPath)
	if err != nil {
		return web.Fail(err)
	}

	rel := storage.CleanRel(r.URL.Query().Get("path"))
	if rel == "" {
		return web.Abort(http.StatusNotFound)
	}
	name := path.Base(rel)
	if storage.HasHiddenPart(rel) {
		return web.Abort(http.StatusNotFound)
	}

	target, err := box.Resolve(root, rel)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	info, err := os.Lstat(target)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	if info.IsDir() && !inline {
		return zipdownload.Response(r, target, name)
	}
	if !info.Mode().IsRegular() {
		return web.Abort(http.StatusNotFound)
	}

	if inline && pictures.NeedsPreview(name) {
		// Browsers can't show HEIC, so they get a JPEG made from it.
		preview, err := box.Preview(r, root, rel)
		if err != nil {
			return web.Abort(http.StatusNotFound)
		}

		return pictureResponse(preview)
	}

	if inline {
		return previews.Response(target, name)
	}
	out := web.Download(target, name)
	out.Header.Set("X-Content-Type-Options", "nosniff")

	return out
}

// Directories lists the folders in one place, to choose where to move something.
func Directories(r *web.Request) *web.Response {
	access, ok, res := loadFolder(r, true)
	if !ok {
		return res
	}

	box := services.From(r).Box
	root, err := box.FolderRoot(access.Folder.DiskPath)
	if err != nil {
		return web.Fail(err)
	}
	entries, err := box.List(root, storage.CleanRel(r.URL.Query().Get("path")))
	if err != nil {
		if errors.Is(err, storage.ErrInvalidPath) || os.IsNotExist(err) || errors.Is(err, syscall.ENOTDIR) {
			return web.Abort(http.StatusNotFound)
		}

		return web.Fail(err)
	}

	directories := []crumb{}
	for _, entry := range entries {
		if entry.Kind == "dir" {
			directories = append(directories, crumb{Name: entry.Name, Path: entry.Path})
		}
	}

	return web.JSON(map[string]any{"directories": directories})
}

func MakeDir(r *web.Request) *web.Response {
	access, ok, res := loadFolder(r, true)
	if !ok {
		return res
	}

	input, err := r.Validate[mkdirForm]()
	if err != nil {
		return web.Fail(err)
	}

	svc := services.From(r)
	box := svc.Box
	root, err := box.FolderRoot(access.Folder.DiskPath)
	if err != nil {
		return web.Fail(err)
	}

	created, err := box.MakeDir(root, input.Dir, input.Name)
	if err != nil {
		return mapStorageError("name", err)
	}

	svc.PublishFolderFilesChanged(r, access.Folder, services.OriginFromRequest(r), []string{created}, nil, nil, &realtime.ChangeSummary{
		Action: "added",
		Count:  1,
		Name:   path.Base(created),
	})

	return web.Back()
}

func Rename(r *web.Request) *web.Response {
	access, ok, res := loadFolder(r, true)
	if !ok {
		return res
	}

	input, err := r.Validate[renameForm]()
	if err != nil {
		return web.Fail(err)
	}

	svc := services.From(r)
	box := svc.Box
	root, err := box.FolderRoot(access.Folder.DiskPath)
	if err != nil {
		return web.Fail(err)
	}

	trashed, err := services.TrashedPaths(r, access.Folder.ID)
	if err != nil {
		return web.Fail(err)
	}
	oldPath := storage.CleanExact(input.Path)
	renamed, err := box.Rename(root, input.Path, input.Name, trashed...)
	if err != nil {
		return mapStorageError("name", err)
	}

	if renamed != oldPath {
		svc.PublishFolderFilesChanged(
			r,
			access.Folder,
			services.OriginFromRequest(r),
			[]string{renamed},
			[]string{oldPath},
			[]realtime.RenameDelta{{From: oldPath, To: renamed}},
			&realtime.ChangeSummary{
				Action: "renamed",
				Count:  1,
				Name:   path.Base(oldPath),
				ToName: path.Base(renamed),
			},
		)
	}

	return backFrom(r, access.Folder.ID, input.Path, renamed)
}

func Move(r *web.Request) *web.Response {
	access, ok, res := loadFolder(r, true)
	if !ok {
		return res
	}

	input, err := r.Validate[moveForm]()
	if err != nil {
		return web.Fail(err)
	}

	svc := services.From(r)
	box := svc.Box
	root, err := box.FolderRoot(access.Folder.DiskPath)
	if err != nil {
		return web.Fail(err)
	}

	if input.Paths != nil {
		return moveSeveral(r, access, root, input.Paths, input.TargetDir)
	}

	trashed, err := services.TrashedPaths(r, access.Folder.ID)
	if err != nil {
		return web.Fail(err)
	}
	oldPath := storage.CleanExact(input.Path)
	moved, err := box.Move(root, input.Path, input.TargetDir, trashed...)
	if err != nil {
		return mapStorageError("target_dir", err)
	}

	if moved != oldPath {
		svc.PublishFolderFilesChanged(
			r,
			access.Folder,
			services.OriginFromRequest(r),
			[]string{moved},
			[]string{oldPath},
			[]realtime.RenameDelta{{From: oldPath, To: moved}},
			&realtime.ChangeSummary{
				Action: "moved",
				Count:  1,
				Name:   path.Base(oldPath),
				ToName: path.Base(moved),
			},
		)
	}

	return backFrom(r, access.Folder.ID, input.Path, moved)
}

func Trash(r *web.Request) *web.Response {
	access, ok, res := loadFolder(r, true)
	if !ok {
		return res
	}

	input, err := r.Validate[trashForm]()
	if err != nil {
		return web.Fail(err)
	}

	box := services.From(r).Box
	root, err := box.FolderRoot(access.Folder.DiskPath)
	if err != nil {
		return web.Fail(err)
	}

	if input.Paths != nil {
		return trashSeveral(r, access, root, input.Paths)
	}

	cleaned := storage.CleanRel(input.Path)
	// Conflict copies are trashed from the Conflicts page, not here, so hidden paths are refused outright.
	if storage.HasHiddenPart(cleaned) {
		return mapStorageError("path", storage.ErrInvalidPath)
	}
	item, err := trashOne(r, access, root, cleaned)
	if err != nil {
		if errors.Is(err, errTrashRecord) {
			return web.Fail(err)
		}

		return mapStorageError("path", err)
	}

	svc := services.From(r)
	origin := services.OriginFromRequest(r)
	svc.PublishFolderFilesChanged(r, access.Folder, origin, nil, []string{cleaned}, nil, &realtime.ChangeSummary{
		Action: "removed",
		Count:  1,
		Name:   item.Name,
	})
	svc.PublishTrashItemAdded(r, access.Folder, item, origin)

	r.Session().Flash("notice", "Moved "+item.Name+" to Trash.")

	return backFrom(r, access.Folder.ID, cleaned, "")
}

// backFrom returns to the page that a change was made on. When that page is the changed directory itself, it follows it
// to where it is now, or to the directory it was in when now is empty.
func backFrom(r *web.Request, folderID int64, was, now string) *web.Response {
	page, err := url.Parse(r.Header.Get("Referer"))
	if err != nil || page.Path != fmt.Sprintf("/folders/%d", folderID) {
		return web.Back()
	}
	was = storage.CleanRel(was)
	if was == "" || storage.CleanRel(page.Query().Get("path")) != was {
		return web.Back()
	}
	if now == "" {
		now = storage.CleanRel(path.Dir(was))
	}
	if now == "" {
		return web.Redirect(page.Path)
	}

	return web.Redirect(page.Path + "?path=" + url.QueryEscape(now))
}

// errTrashRecord means the item was moved to Trash but its record could not be
// saved, so it was put back where it was.
var errTrashRecord = errors.New("could not record the trashed item")

// trashOne moves one cleaned path to Trash and records it, putting it back if
// the record can't be saved.
func trashOne(r *web.Request, access accounts.AccessibleFolder, root, cleaned string) (models.TrashItem, error) {
	box := services.From(r).Box
	key, name, kind, size, err := box.MoveToTrash(root, cleaned)
	if err != nil {
		return models.TrashItem{}, err
	}

	item := models.TrashItem{
		FolderID:     access.Folder.ID,
		DeletedBy:    models.CurrentUser(r).ID,
		OriginalPath: cleaned,
		Name:         name,
		Kind:         kind,
		Size:         size,
		TrashKey:     key,
		DeletedAt:    date.Now(r),
	}
	if err := model.Create(r, &item); err != nil {
		// Roll back the file move if persisting metadata fails.
		_, _ = box.RestoreFromTrash(root, key, cleaned)

		return models.TrashItem{}, errors.Join(errTrashRecord, err)
	}

	return item, nil
}

func loadFolder(r *web.Request, requireEdit bool) (accounts.AccessibleFolder, bool, *web.Response) {
	id, err := r.PathInt("folder")
	if err != nil {
		return accounts.AccessibleFolder{}, false, web.Abort(http.StatusNotFound)
	}

	access, err := accounts.FindAccessibleFolder(r, models.CurrentUser(r), id)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return accounts.AccessibleFolder{}, false, web.Abort(http.StatusNotFound)
		}
		if errors.Is(err, accounts.ErrForbidden) {
			return accounts.AccessibleFolder{}, false, web.Abort(http.StatusForbidden)
		}

		return accounts.AccessibleFolder{}, false, web.Fail(err)
	}
	if requireEdit && !access.CanEdit() {
		return accounts.AccessibleFolder{}, false, web.Abort(http.StatusForbidden)
	}

	return access, true, nil
}

func mapStorageError(field string, err error) *web.Response {
	switch {
	case errors.Is(err, storage.ErrInvalidName):
		return web.Fail(&web.InputError{
			Fields: validation.Errors{{Field: field, Messages: []string{"Choose a valid name without slashes."}}},
		})
	case errors.Is(err, storage.ErrAlreadyExists):
		return web.Fail(&web.InputError{
			Fields: validation.Errors{{Field: field, Messages: []string{"Something with that name already exists there."}}},
		})
	case errors.Is(err, storage.ErrInvalidPath):
		return web.Fail(&web.InputError{
			Fields: validation.Errors{{Field: field, Messages: []string{"That location is not allowed."}}},
		})
	case os.IsNotExist(err):
		return web.Abort(http.StatusNotFound)
	default:
		return web.Fail(err)
	}
}

func buildBreadcrumbs(rel string) []crumb {
	if rel == "" {
		return []crumb{}
	}

	parts := strings.Split(rel, "/")
	crumbs := make([]crumb, 0, len(parts))
	acc := ""
	for _, p := range parts {
		if acc == "" {
			acc = p
		} else {
			acc += "/" + p
		}
		crumbs = append(crumbs, crumb{Name: p, Path: acc})
	}

	return crumbs
}
