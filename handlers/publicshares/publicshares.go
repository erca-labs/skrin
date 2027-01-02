// Package publicshares serves public view/download links and upload-only drop links at /s/{slug}.
package publicshares

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/accounts"
	"app/internal/pictures"
	"app/internal/previews"
	"app/internal/realtime"
	"app/internal/storage"
	uploadstore "app/internal/uploads"
	"app/internal/zipdownload"
	"app/models"
	"app/services"
)

const (
	tusVersion    = "1.0.0"
	tusPatchType  = "application/offset+octet-stream"
	tusExtensions = "creation,termination"
)

type unlockForm struct {
	Password string `json:"password"`
}

func (f *unlockForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Password, rule.Required),
	)
}

func Show(r *web.Request) *web.Response {
	share, folder, ok, errRes := loadShare(r)
	if !ok {
		return errRes
	}

	if share.HasPassword() && !isUnlocked(r, share.Slug) {
		return inertia.Render("SharePassword", inertia.Props{
			"slug": share.Slug,
			"name": share.Name,
			"mode": share.Mode,
		})
	}

	expiresAt := ""
	if share.ExpiresAt != nil {
		expiresAt = share.ExpiresAt.UTC().Format(time.RFC3339)
	}

	if share.Mode == models.ShareModeDrop {
		svc := services.From(r)
		maxBytes := share.EffectiveDropMaxBytes()
		usedBytes := share.UploadedBytes + svc.Uploads.InFlightShareBytes(share.ID)
		remainingBytes := max(int64(0), maxBytes-usedBytes)

		return inertia.Render("ShareDrop", inertia.Props{
			"slug":           share.Slug,
			"name":           share.Name,
			"expiresAt":      expiresAt,
			"maxBytes":       maxBytes,
			"uploadedBytes":  share.UploadedBytes,
			"remainingBytes": remainingBytes,
		})
	}

	box := services.From(r).Box
	root, err := box.FolderRoot(folder.DiskPath)
	if err != nil {
		return web.Fail(err)
	}

	if share.Kind == models.EntryKindFile {
		target, err := box.Resolve(root, share.Path)
		if err != nil {
			return web.Abort(http.StatusNotFound)
		}
		info, err := os.Lstat(target)
		if err != nil || !info.Mode().IsRegular() {
			return web.Abort(http.StatusNotFound)
		}

		return inertia.Render("ShareView", inertia.Props{
			"slug":        share.Slug,
			"name":        share.Name,
			"kind":        share.Kind,
			"size":        info.Size(),
			"previewKind": storage.PreviewKind(share.Name),
			"entries":     []storage.Entry{},
			"expiresAt":   expiresAt,
		})
	}

	entries, err := box.List(root, share.Path)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	// Present entry paths relative to the shared folder root so the parent structure stays private.
	prefix := storage.CleanRel(share.Path)
	if prefix != "" {
		for i := range entries {
			entries[i].Path = strings.TrimPrefix(entries[i].Path, prefix+"/")
		}
	}

	return inertia.Render("ShareView", inertia.Props{
		"slug":        share.Slug,
		"name":        share.Name,
		"kind":        share.Kind,
		"size":        int64(0),
		"previewKind": "",
		"entries":     entries,
		"expiresAt":   expiresAt,
	})
}

func Unlock(r *web.Request) *web.Response {
	share, _, ok, errRes := loadShare(r)
	if !ok {
		return errRes
	}
	if !share.HasPassword() {
		return web.Redirect("/s/" + share.Slug)
	}

	input, err := r.Validate[unlockForm]()
	if err != nil {
		return web.Fail(err)
	}

	attempts := "share|" + r.IPNetwork() + "|" + share.Slug
	if _, err := rate.Attempt(r, attempts, rate.PerMinute(5)); err != nil {
		if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			return web.Fail(tooMany.On("password", "Too many attempts. Try again in :seconds seconds."))
		}

		return web.Fail(err)
	}

	if !hash.Check(input.Password, *share.PasswordHash) {
		return web.Fail(&web.InputError{
			Fields: validation.Errors{{Field: "password", Messages: []string{"Wrong password."}}},
		})
	}

	_ = rate.Clear(r, attempts)
	r.Session().Put(unlockedKey(share.Slug), true)

	return web.Redirect("/s/" + share.Slug)
}

func Download(r *web.Request) *web.Response {
	return serveShared(r, false)
}

func Preview(r *web.Request) *web.Response {
	return serveShared(r, true)
}

func serveShared(r *web.Request, inline bool) *web.Response {
	share, folder, ok, errRes := loadShare(r)
	if !ok {
		return errRes
	}
	if share.Mode != models.ShareModeView {
		return web.Abort(http.StatusForbidden)
	}
	if share.HasPassword() && !isUnlocked(r, share.Slug) {
		return web.Abort(http.StatusForbidden)
	}

	box := services.From(r).Box
	root, err := box.FolderRoot(folder.DiskPath)
	if err != nil {
		return web.Fail(err)
	}

	var target, name string
	// The picture's folder and path within it, for a HEIC preview.
	base, rel := root, share.Path
	if share.Kind == models.EntryKindFile {
		target, err = box.Resolve(root, share.Path)
		name = share.Name
	} else {
		subRoot, rootErr := box.Resolve(root, share.Path)
		if rootErr != nil {
			return web.Abort(http.StatusNotFound)
		}
		base, rel = subRoot, storage.CleanRel(r.URL.Query().Get("path"))
		switch {
		case rel == "" && inline:
			return web.Abort(http.StatusNotFound)
		case rel == "":
			// The whole shared directory, as a ZIP.
			target, name = subRoot, share.Name
		case storage.HasHiddenPart(rel):
			return web.Abort(http.StatusNotFound)
		default:
			target, err = box.Resolve(subRoot, rel)
			name = path.Base(rel)
		}
	}
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}

	info, err := os.Lstat(target)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	isZip := info.IsDir() && share.Kind != models.EntryKindFile && !inline
	if !isZip && !info.Mode().IsRegular() {
		return web.Abort(http.StatusNotFound)
	}

	if !inline {
		if err := model.Update(r, &share, db.Values{"download_count": share.DownloadCount + 1}); err == nil {
			services.From(r).PublishShareCreated(r, folder, share, "")
		}
	}
	if isZip {
		return zipdownload.Response(r, target, name)
	}

	if inline && pictures.NeedsPreview(name) {
		// Browsers can't show HEIC, so they get a JPEG made from it.
		preview, err := box.Preview(r, base, rel)
		if err != nil {
			return web.Abort(http.StatusNotFound)
		}
		out := web.File(preview)
		out.Header.Set("Content-Type", "image/jpeg")
		out.Header.Set("X-Content-Type-Options", "nosniff")
		out.Header.Set("Cache-Control", "private, max-age=86400")

		return out
	}

	if inline {
		return previews.Response(target, name)
	}
	out := web.Download(target, name)
	out.Header.Set("X-Content-Type-Options", "nosniff")

	return out
}

func DropOptions(r *web.Request) *web.Response {
	if _, _, ok, errRes := loadDropShare(r); !ok {
		return errRes
	}

	res := web.NoContent()
	res.Header.Set("Tus-Resumable", tusVersion)
	res.Header.Set("Tus-Version", tusVersion)
	res.Header.Set("Tus-Extension", tusExtensions)
	res.Header.Set("Tus-Max-Size", strconv.FormatInt(services.From(r).Uploads.MaxUploadSize(), 10))

	return res
}

func DropCreate(r *web.Request) *web.Response {
	share, folder, ok, errRes := loadDropShare(r)
	if !ok {
		return errRes
	}
	if r.Header.Get("Tus-Resumable") != tusVersion {
		return tusError(http.StatusPreconditionFailed, "Unsupported tus version.")
	}

	length, err := strconv.ParseInt(strings.TrimSpace(r.Header.Get("Upload-Length")), 10, 64)
	if err != nil || length < 0 {
		return tusError(http.StatusBadRequest, "Missing or invalid Upload-Length header.")
	}

	meta := parseMetadata(r.Header.Get("Upload-Metadata"))
	filename := meta["filename"]
	if filename == "" {
		return tusError(http.StatusBadRequest, "Missing filename metadata.")
	}

	svc := services.From(r)
	root, err := svc.Box.FolderRoot(folder.DiskPath)
	if err != nil {
		return web.Fail(err)
	}

	up, err := svc.Uploads.CreateDrop(folder.ID, share.CreatedBy, root, share.Path, filename, length, uploadstore.DropQuota{
		ShareID:  share.ID,
		MaxBytes: share.EffectiveDropMaxBytes(),
		RefreshUploadedBytes: func() (int64, error) {
			fresh, err := model.Query[models.Share]().Find(r, share.ID)
			if err != nil {
				return 0, err
			}

			return fresh.UploadedBytes, nil
		},
	})
	if err != nil {
		switch {
		case errors.Is(err, uploadstore.ErrTooLarge):
			return tusError(http.StatusRequestEntityTooLarge, "File exceeds maximum allowed size.")
		case errors.Is(err, uploadstore.ErrDropLimitExceeded):
			return tusError(http.StatusRequestEntityTooLarge, "This drop link has reached its size limit. Ask the owner for a new link or try a smaller file.")
		case errors.Is(err, uploadstore.ErrInsufficientSpace):
			return tusError(http.StatusInsufficientStorage, "Not enough free disk space on the server to receive this file. Let the owner know and try again later.")
		case errors.Is(err, storage.ErrInvalidName), errors.Is(err, storage.ErrInvalidPath):
			return tusError(http.StatusBadRequest, "Invalid filename.")
		case errors.Is(err, storage.ErrNoFreeName):
			return dropFinalizeError(err)
		default:
			return web.Fail(err)
		}
	}

	if up.Length == 0 {
		if err := finalizeDropUpload(r, svc, folder, share.ID, up, root); err != nil {
			return dropFinalizeError(err)
		}
	}

	res := web.NoContent()
	res.Status = http.StatusCreated
	res.Header.Set("Tus-Resumable", tusVersion)
	res.Header.Set("Location", fmt.Sprintf("/s/%s/uploads/%s", share.Slug, up.ID))
	res.Header.Set("Upload-Offset", strconv.FormatInt(up.Offset, 10))

	return res
}

func DropHead(r *web.Request) *web.Response {
	share, _, ok, errRes := loadDropShare(r)
	if !ok {
		return errRes
	}
	if r.Header.Get("Tus-Resumable") != tusVersion {
		return tusError(http.StatusPreconditionFailed, "Unsupported tus version.")
	}

	up, err := services.From(r).Uploads.Get(r.PathValue("upload"))
	if err != nil || !matchesDropShare(up, share) {
		return tusError(http.StatusNotFound, "Upload not found.")
	}

	res := web.NoContent()
	res.Status = http.StatusOK
	res.Header.Set("Tus-Resumable", tusVersion)
	res.Header.Set("Upload-Offset", strconv.FormatInt(up.Offset, 10))
	res.Header.Set("Upload-Length", strconv.FormatInt(up.Length, 10))
	res.Header.Set("Cache-Control", "no-store")

	return res
}

func DropPatch(r *web.Request) *web.Response {
	share, folder, ok, errRes := loadDropShare(r)
	if !ok {
		return errRes
	}
	if r.Header.Get("Tus-Resumable") != tusVersion {
		return tusError(http.StatusPreconditionFailed, "Unsupported tus version.")
	}
	if !strings.HasPrefix(r.Header.Get("Content-Type"), tusPatchType) {
		return tusError(http.StatusUnsupportedMediaType, "Expected application/offset+octet-stream.")
	}

	offset, err := strconv.ParseInt(strings.TrimSpace(r.Header.Get("Upload-Offset")), 10, 64)
	if err != nil || offset < 0 {
		return tusError(http.StatusBadRequest, "Missing or invalid Upload-Offset header.")
	}

	svc := services.From(r)
	id := r.PathValue("upload")
	existing, err := svc.Uploads.Get(id)
	if err != nil || !matchesDropShare(existing, share) {
		return tusError(http.StatusNotFound, "Upload not found.")
	}

	up, err := svc.Uploads.Append(id, offset, r.Body)
	if err != nil {
		if errors.Is(err, uploadstore.ErrOffsetMismatch) {
			return tusError(http.StatusConflict, "Upload offset mismatch.")
		}
		if errors.Is(err, uploadstore.ErrTooLarge) {
			return tusError(http.StatusRequestEntityTooLarge, "Chunk exceeds limit.")
		}

		return web.Fail(err)
	}

	if up.Offset == up.Length {
		root, err := svc.Box.FolderRoot(folder.DiskPath)
		if err != nil {
			return web.Fail(err)
		}
		if err := finalizeDropUpload(r, svc, folder, share.ID, up, root); err != nil {
			return dropFinalizeError(err)
		}
	}

	res := web.NoContent()
	res.Header.Set("Tus-Resumable", tusVersion)
	res.Header.Set("Upload-Offset", strconv.FormatInt(up.Offset, 10))

	return res
}

func DropDestroy(r *web.Request) *web.Response {
	share, _, ok, errRes := loadDropShare(r)
	if !ok {
		return errRes
	}
	if r.Header.Get("Tus-Resumable") != tusVersion {
		return tusError(http.StatusPreconditionFailed, "Unsupported tus version.")
	}

	svc := services.From(r)
	id := r.PathValue("upload")
	existing, err := svc.Uploads.Get(id)
	if err != nil || !matchesDropShare(existing, share) {
		return tusError(http.StatusNotFound, "Upload not found.")
	}
	if err := svc.Uploads.Delete(id); err != nil {
		return web.Fail(err)
	}

	res := web.NoContent()
	res.Header.Set("Tus-Resumable", tusVersion)

	return res
}

func loadShare(r *web.Request) (models.Share, models.Folder, bool, *web.Response) {
	slug := r.PathValue("slug")
	share, err := model.Query[models.Share]().WhereEq("slug", slug).First(r)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return models.Share{}, models.Folder{}, false, web.Abort(http.StatusNotFound)
		}

		return models.Share{}, models.Folder{}, false, web.Fail(err)
	}
	if share.IsExpired(date.Now(r)) || storage.HasHiddenPart(share.Path) {
		return models.Share{}, models.Folder{}, false, web.Abort(http.StatusNotFound)
	}
	maker, err := model.Query[models.User]().Find(r, share.CreatedBy)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return models.Share{}, models.Folder{}, false, web.Abort(http.StatusNotFound)
		}

		return models.Share{}, models.Folder{}, false, web.Fail(err)
	}
	// Links made by someone who is blocked are paused until they're unblocked.
	if maker.BlockedAt != nil {
		return models.Share{}, models.Folder{}, false, web.Abort(http.StatusNotFound)
	}

	// A link gives no more access than its maker has to the folder right now.
	access, err := accounts.FindAccessibleFolder(r, &maker, share.FolderID)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok || errors.Is(err, accounts.ErrForbidden) {
			return models.Share{}, models.Folder{}, false, web.Abort(http.StatusNotFound)
		}

		return models.Share{}, models.Folder{}, false, web.Fail(err)
	}
	if share.Mode == models.ShareModeDrop && !access.CanEdit() {
		return models.Share{}, models.Folder{}, false, web.Abort(http.StatusNotFound)
	}

	return share, access.Folder, true, nil
}

func loadDropShare(r *web.Request) (models.Share, models.Folder, bool, *web.Response) {
	share, folder, ok, errRes := loadShare(r)
	if !ok {
		return models.Share{}, models.Folder{}, false, errRes
	}
	if share.Mode != models.ShareModeDrop {
		return models.Share{}, models.Folder{}, false, tusError(http.StatusForbidden, "This link does not accept uploads.")
	}
	if share.HasPassword() && !isUnlocked(r, share.Slug) {
		return models.Share{}, models.Folder{}, false, tusError(http.StatusForbidden, "Unlock this link first.")
	}

	return share, folder, true, nil
}

func matchesDropShare(up uploadstore.Upload, share models.Share) bool {
	if up.FolderID != share.FolderID || up.Dir != storage.CleanRel(share.Path) {
		return false
	}

	return up.ShareID == 0 || up.ShareID == share.ID
}

func finalizeDropUpload(r *web.Request, svc *services.Services, folder models.Folder, shareID int64, up uploadstore.Upload, root string) error {
	finalRel, err := svc.Uploads.FinalizeWith(up, root, func() error {
		_, err := db.Table("shares").
			WhereEq("id", shareID).
			Update(r, db.Values{
				"upload_count":   db.Raw("upload_count + ?", 1),
				"uploaded_bytes": db.Raw("uploaded_bytes + ?", up.Length),
				"updated_at":     date.Now(r),
			})

		return err
	})
	if err != nil {
		return err
	}

	origin := services.OriginFromRequest(r)
	svc.PublishFolderFilesChanged(r, folder, origin, []string{finalRel}, nil, nil, &realtime.ChangeSummary{
		Action: "added",
		Count:  1,
		Name:   path.Base(finalRel),
	})
	svc.PublishShareDropQuota(r, folder, shareID, origin)

	return nil
}

// dropFinalizeError isn't a 409, which the client reads as an offset mismatch.
func dropFinalizeError(err error) *web.Response {
	if errors.Is(err, storage.ErrNoFreeName) {
		return tusError(http.StatusUnprocessableEntity, "There are too many files with this name here. Rename the file, then try again.")
	}

	return web.Fail(err)
}

func unlockedKey(slug string) string {
	return "share_unlocked:" + slug
}

func isUnlocked(r *web.Request, slug string) bool {
	ok, found := r.Session().Value[bool](unlockedKey(slug))

	return found && ok
}

func tusError(status int, message string) *web.Response {
	res := web.Text(message)
	res.Status = status
	res.Header.Set("Tus-Resumable", tusVersion)

	return res
}

func parseMetadata(header string) map[string]string {
	out := make(map[string]string)
	for _, pair := range strings.Split(header, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		key, encoded, hasValue := strings.Cut(pair, " ")
		if !hasValue {
			out[key] = ""
			continue
		}
		decoded, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			continue
		}
		out[key] = string(decoded)
	}

	return out
}
