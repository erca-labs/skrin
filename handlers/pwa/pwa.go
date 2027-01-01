// Package pwa serves the service worker, web app manifest, and the pages the
// service worker shows by itself, with explicit content types and revalidation headers.
package pwa

import (
	"go.laravel.com/config"
	"go.laravel.com/web"
)

func ServiceWorker(r *web.Request) *web.Response {
	return serve(r, "sw.js", "text/javascript; charset=utf-8")
}

func Manifest(r *web.Request) *web.Response {
	return serve(r, "site.webmanifest", "application/manifest+json; charset=utf-8")
}

func Offline(r *web.Request) *web.Response {
	return serve(r, "offline.html", "text/html; charset=utf-8")
}

// Opening is what the service worker shows while a page is slow to arrive.
func Opening(r *web.Request) *web.Response {
	return serve(r, "opening.html", "text/html; charset=utf-8")
}

func serve(r *web.Request, name, contentType string) *web.Response {
	target := config.From(r.Context()).App.PublicPath(name)
	res := web.File(target)
	res.Header.Set("Content-Type", contentType)
	res.Header.Set("Cache-Control", "no-cache")
	res.Header.Set("X-Content-Type-Options", "nosniff")

	return res
}
