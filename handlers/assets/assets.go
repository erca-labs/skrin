// Package assets serves Vite's build output, which has a content hash in every
// file name and so never changes.
package assets

import (
	"mime"
	"net/http"
	"os"
	"path"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/web"
)

// Show serves a built file, as the gzipped copy that the build put next to it
// when the browser accepts one.
func Show(r *web.Request) *web.Response {
	name := r.PathValue("file")
	if name != path.Base(name) || strings.HasPrefix(name, ".") {
		return web.Abort(http.StatusNotFound)
	}
	target := config.From(r).App.PublicPath("build", "assets", name)
	if !isFile(target) {
		return web.Abort(http.StatusNotFound)
	}

	gzipped := strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") && isFile(target+".gz")
	if gzipped {
		target += ".gz"
	}

	res := web.File(target)
	if contentType := mime.TypeByExtension(path.Ext(name)); contentType != "" {
		res.Header.Set("Content-Type", contentType)
	}
	if gzipped {
		res.Header.Set("Content-Encoding", "gzip")
	}
	res.Header.Set("Vary", "Accept-Encoding")
	res.Header.Set("Cache-Control", "public, max-age=31536000, immutable")

	return res
}

func isFile(target string) bool {
	info, err := os.Stat(target)

	return err == nil && info.Mode().IsRegular()
}
