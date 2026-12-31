// Package zipdownload streams a directory to the browser as a ZIP download.
package zipdownload

import (
	"io"
	"net/http"

	"go.laravel.com/web"

	"app/internal/storage"
)

// Response streams the directory at dir, an absolute path from Resolve that
// the caller has checked access to, as a download named name.zip whose
// entries sit under name/.
//
// The status and headers go out before the first file is read, so a failure
// part way can't become an error page. Instead the connection is broken, and
// the browser reports a failed download rather than saving a ZIP that looks
// complete but isn't.
func Response(r *web.Request, dir, name string) *web.Response {
	return stream(r, name, func(w io.Writer) error {
		return storage.ZipDir(r, w, dir, name)
	})
}

// Items streams items, cleaned paths relative to the folder root root that
// the caller has checked with storage.CheckZipItems, as one download named
// top.zip, the way storage.ZipItems lays them out. It fails the same way as
// Response.
func Items(r *web.Request, root, top string, items []string) *web.Response {
	return stream(r, top, func(w io.Writer) error {
		return storage.ZipItems(r, w, root, top, items)
	})
}

func stream(r *web.Request, name string, write func(io.Writer) error) *web.Response {
	res := web.StreamDownload(storage.ZipName(name), func(w io.Writer) error {
		err := write(w)
		// When the request's context ends, the visitor left, so there is
		// nobody to tell, or the server is stopping. Laravel would end that
		// response cleanly, so break the connection here instead.
		if err != nil && r.Context().Err() != nil {
			panic(http.ErrAbortHandler)
		}

		// Laravel reports any other error and breaks the connection.
		return err
	})
	res.Header.Set("Content-Type", "application/zip")
	res.Header.Set("X-Content-Type-Options", "nosniff")
	res.Header.Set("Cache-Control", "private, no-store")

	return res
}
