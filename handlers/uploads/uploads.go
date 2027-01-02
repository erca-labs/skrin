// Package uploads exposes a tus 1.0.0 resumable upload endpoint scoped to a folder.
package uploads

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strconv"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/accounts"
	"app/internal/realtime"
	"app/internal/storage"
	uploadstore "app/internal/uploads"
	"app/models"
	"app/services"
)

const (
	tusVersion    = "1.0.0"
	tusPatchType  = "application/offset+octet-stream"
	tusExtensions = "creation,termination"
)

func Options(r *web.Request) *web.Response {
	res := web.NoContent()
	res.Header.Set("Tus-Resumable", tusVersion)
	res.Header.Set("Tus-Version", tusVersion)
	res.Header.Set("Tus-Extension", tusExtensions)
	res.Header.Set("Tus-Max-Size", strconv.FormatInt(services.From(r).Uploads.MaxUploadSize(), 10))

	return res
}

func Create(r *web.Request) *web.Response {
	if !hasTusVersion(r) {
		return tusError(http.StatusPreconditionFailed, "Unsupported tus version.")
	}

	access, ok, errRes := loadEditableFolder(r)
	if !ok {
		return errRes
	}

	lengthStr := strings.TrimSpace(r.Header.Get("Upload-Length"))
	length, err := strconv.ParseInt(lengthStr, 10, 64)
	if err != nil || length < 0 {
		return tusError(http.StatusBadRequest, "Missing or invalid Upload-Length header.")
	}

	meta := parseMetadata(r.Header.Get("Upload-Metadata"))
	filename := meta["filename"]
	if filename == "" {
		return tusError(http.StatusBadRequest, "Missing filename metadata.")
	}
	dir := meta["dir"]

	svc := services.From(r)
	root, err := svc.Box.FolderRoot(access.Folder.DiskPath)
	if err != nil {
		return web.Fail(err)
	}

	up, err := svc.Uploads.Create(access.Folder.ID, models.CurrentUser(r).ID, root, dir, filename, length)
	if err != nil {
		switch {
		case errors.Is(err, uploadstore.ErrTooLarge):
			return tusError(http.StatusRequestEntityTooLarge, "File exceeds maximum allowed size.")
		case errors.Is(err, uploadstore.ErrInsufficientSpace):
			return tusError(http.StatusInsufficientStorage, "Not enough free disk space on the server to store this file. Free up space and try again.")
		case errors.Is(err, storage.ErrInvalidName), errors.Is(err, storage.ErrInvalidPath):
			return tusError(http.StatusBadRequest, "Invalid filename or folder path.")
		case errors.Is(err, storage.ErrNoFreeName):
			return noFreeName()
		default:
			if res, ok := notDirectory(err); ok {
				return res
			}
			return web.Fail(err)
		}
	}

	// Zero-byte files are complete immediately.
	if up.Length == 0 {
		finalRel, err := svc.Uploads.Finalize(up, root)
		if err != nil {
			return finalizeError(err)
		}
		svc.PublishFolderFilesChanged(r, access.Folder, services.OriginFromRequest(r), []string{finalRel}, nil, nil, &realtime.ChangeSummary{
			Action: "added",
			Count:  1,
			Name:   path.Base(finalRel),
		})
	}

	res := web.NoContent()
	res.Status = http.StatusCreated
	res.Header.Set("Tus-Resumable", tusVersion)
	res.Header.Set("Location", fmt.Sprintf("/folders/%d/uploads/%s", access.Folder.ID, up.ID))
	res.Header.Set("Upload-Offset", strconv.FormatInt(up.Offset, 10))

	return res
}

func Head(r *web.Request) *web.Response {
	if !hasTusVersion(r) {
		return tusError(http.StatusPreconditionFailed, "Unsupported tus version.")
	}

	access, ok, errRes := loadEditableFolder(r)
	if !ok {
		return errRes
	}

	up, err := services.From(r).Uploads.Get(r.PathValue("upload"))
	if err != nil || up.FolderID != access.Folder.ID || up.ShareID != 0 {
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

func Patch(r *web.Request) *web.Response {
	if !hasTusVersion(r) {
		return tusError(http.StatusPreconditionFailed, "Unsupported tus version.")
	}
	if !strings.HasPrefix(r.Header.Get("Content-Type"), tusPatchType) {
		return tusError(http.StatusUnsupportedMediaType, "Expected application/offset+octet-stream.")
	}

	access, ok, errRes := loadEditableFolder(r)
	if !ok {
		return errRes
	}

	offset, err := strconv.ParseInt(strings.TrimSpace(r.Header.Get("Upload-Offset")), 10, 64)
	if err != nil || offset < 0 {
		return tusError(http.StatusBadRequest, "Missing or invalid Upload-Offset header.")
	}

	svc := services.From(r)
	id := r.PathValue("upload")
	existing, err := svc.Uploads.Get(id)
	if err != nil || existing.FolderID != access.Folder.ID || existing.ShareID != 0 {
		return tusError(http.StatusNotFound, "Upload not found.")
	}

	up, err := svc.Uploads.Append(id, offset, r.Body)
	if err != nil {
		switch {
		case errors.Is(err, uploadstore.ErrOffsetMismatch):
			return tusError(http.StatusConflict, "Upload offset does not match server offset.")
		case errors.Is(err, uploadstore.ErrTooLarge):
			return tusError(http.StatusRequestEntityTooLarge, "Chunk exceeds upload size limit.")
		case errors.Is(err, uploadstore.ErrNotFound), errors.Is(err, uploadstore.ErrBadID):
			return tusError(http.StatusNotFound, "Upload not found.")
		default:
			return web.Fail(err)
		}
	}

	if up.Offset == up.Length {
		root, err := svc.Box.FolderRoot(access.Folder.DiskPath)
		if err != nil {
			return web.Fail(err)
		}
		finalRel, err := svc.Uploads.Finalize(up, root)
		if err != nil {
			return finalizeError(err)
		}
		svc.PublishFolderFilesChanged(r, access.Folder, services.OriginFromRequest(r), []string{finalRel}, nil, nil, &realtime.ChangeSummary{
			Action: "added",
			Count:  1,
			Name:   path.Base(finalRel),
		})
	}

	res := web.NoContent()
	res.Header.Set("Tus-Resumable", tusVersion)
	res.Header.Set("Upload-Offset", strconv.FormatInt(up.Offset, 10))

	return res
}

func Destroy(r *web.Request) *web.Response {
	if !hasTusVersion(r) {
		return tusError(http.StatusPreconditionFailed, "Unsupported tus version.")
	}

	access, ok, errRes := loadEditableFolder(r)
	if !ok {
		return errRes
	}

	svc := services.From(r)
	id := r.PathValue("upload")
	existing, err := svc.Uploads.Get(id)
	if err != nil || existing.FolderID != access.Folder.ID || existing.ShareID != 0 {
		return tusError(http.StatusNotFound, "Upload not found.")
	}
	if err := svc.Uploads.Delete(id); err != nil {
		return web.Fail(err)
	}

	res := web.NoContent()
	res.Header.Set("Tus-Resumable", tusVersion)

	return res
}

func loadEditableFolder(r *web.Request) (accounts.AccessibleFolder, bool, *web.Response) {
	id, err := r.PathInt("folder")
	if err != nil {
		return accounts.AccessibleFolder{}, false, tusError(http.StatusNotFound, "Folder not found.")
	}

	access, err := accounts.FindAccessibleFolder(r, models.CurrentUser(r), id)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return accounts.AccessibleFolder{}, false, tusError(http.StatusNotFound, "Folder not found.")
		}
		if errors.Is(err, accounts.ErrForbidden) {
			return accounts.AccessibleFolder{}, false, tusError(http.StatusForbidden, "Forbidden.")
		}

		return accounts.AccessibleFolder{}, false, web.Fail(err)
	}
	if !access.CanEdit() {
		return accounts.AccessibleFolder{}, false, tusError(http.StatusForbidden, "Viewers cannot upload files.")
	}

	return access, true, nil
}

// notDirectory explains a file standing where a folder upload needs a directory.
func notDirectory(err error) (*web.Response, bool) {
	notDir, ok := errors.AsType[*uploadstore.NotDirectoryError](err)
	if !ok {
		return nil, false
	}

	return tusError(http.StatusConflict, fmt.Sprintf("A file named “%s” is where a folder should be. Rename or move that file, then try again.", notDir.Name())), true
}

func finalizeError(err error) *web.Response {
	if res, ok := notDirectory(err); ok {
		return res
	}
	if errors.Is(err, storage.ErrInvalidPath) || errors.Is(err, storage.ErrInvalidName) {
		return tusError(http.StatusBadRequest, "Invalid filename or folder path.")
	}
	if errors.Is(err, storage.ErrNoFreeName) {
		return noFreeName()
	}

	return web.Fail(err)
}

// noFreeName isn't a 409, which the client reads as an offset mismatch.
func noFreeName() *web.Response {
	return tusError(http.StatusUnprocessableEntity, "There are too many files with this name here. Rename the file, then try again.")
}

func hasTusVersion(r *web.Request) bool {
	return r.Header.Get("Tus-Resumable") == tusVersion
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
