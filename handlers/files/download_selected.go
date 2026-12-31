package files

import (
	"encoding/json"
	"net/http"
	"os"
	"path"

	"go.laravel.com/web"

	"app/internal/storage"
	"app/internal/zipdownload"
	"app/services"
)

// downloadForm names the selected items, and the directory being viewed, which
// names the ZIP.
type downloadForm struct {
	Paths []string `json:"paths"`
	Dir   string   `json:"dir"`
}

// downloadRefusal is what the folder page reads when nothing was downloaded.
// The browser posts the form into a hidden frame, so the page reads the text
// of this response from there.
type downloadRefusal struct {
	Message string    `json:"message"`
	Failed  []failure `json:"failed"`
}

// nothingDownloaded heads the list of items that stopped a download.
const nothingDownloaded = "Nothing was downloaded."

// DownloadSelected sends what was selected on the folder page: one file as
// itself, one directory as its own ZIP, and several items as one ZIP named
// after the directory being viewed. The paths come in a form POST, since up to
// 500 of them don't fit in a URL, and the browser saves the answer as a
// download, so the ZIP streams to disk.
//
// Every item is checked before anything is sent. If any is gone or not
// allowed, nothing is downloaded and the answer names them.
func DownloadSelected(r *web.Request) *web.Response {
	access, ok, res := loadFolder(r, false)
	if !ok {
		return res
	}

	input, err := r.Bind[downloadForm]()
	if err != nil {
		return refuse("Something in the request was not right. Reload the page and try again.", nil)
	}
	if len(input.Paths) == 0 {
		return refuse("Choose at least one item.", nil)
	}
	if len(input.Paths) > maxPaths {
		return refuse("Choose up to 500 items at a time.", nil)
	}

	box := services.From(r).Box
	root, err := box.FolderRoot(access.Folder.DiskPath)
	if err != nil {
		return web.Fail(err)
	}

	picked, failed := selection(input.Paths)
	if len(picked) > 0 {
		missing, err := storage.CheckZipItems(root, picked)
		if err != nil {
			return web.Fail(err)
		}
		for _, p := range missing {
			failed = append(failed, failure{Path: p, Name: path.Base(p), Reason: reasonGone})
		}
	}
	if len(failed) > 0 {
		return refuse(nothingDownloaded, failed)
	}

	if len(picked) == 1 {
		return downloadOne(r, root, picked[0])
	}

	top := access.Folder.Name
	if dir := storage.CleanRel(input.Dir); dir != "" && !storage.HasHiddenPart(dir) {
		top = path.Base(dir)
	}

	return zipdownload.Items(r, root, top, picked)
}

// downloadOne sends one checked item the way its own Download does.
func downloadOne(r *web.Request, root, rel string) *web.Response {
	target, err := services.From(r).Box.Resolve(root, rel)
	if err != nil {
		return refuse(nothingDownloaded, []failure{{Path: rel, Name: path.Base(rel), Reason: reasonNotAllowed}})
	}
	info, err := os.Lstat(target)
	if err != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
		return refuse(nothingDownloaded, []failure{{Path: rel, Name: path.Base(rel), Reason: reasonGone}})
	}
	if info.IsDir() {
		return zipdownload.Response(r, target, path.Base(rel))
	}

	out := web.Download(target, path.Base(rel))
	out.Header.Set("X-Content-Type-Options", "nosniff")

	return out
}

// refuse answers in plain text, so the browser shows it as text in the frame
// and the page can read it from there.
func refuse(message string, failed []failure) *web.Response {
	if failed == nil {
		failed = []failure{}
	}
	body, _ := json.Marshal(downloadRefusal{Message: message, Failed: failed})

	return web.Text(string(body)).
		WithStatus(http.StatusUnprocessableEntity).
		WithHeader("Content-Type", "text/plain; charset=utf-8").
		WithHeader("Cache-Control", "no-store")
}
