package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/assets"
	"app/handlers/pwa"
	"app/handlers/status"
)

// Bare registers stateless endpoints that need no session, CSRF, or URL prefix.
func Bare(route *routing.Router, _ *config.Config) {
	route.Get("/ready", status.Ready)
	route.Get("/build/assets/{file}", assets.Show)

	// Browsers may ask for these without cookies, or while the user signs in. A new session in the answer would take
	// the place of the one they have, and sign them out.
	route.Get("/sw.js", pwa.ServiceWorker)
	route.Get("/site.webmanifest", pwa.Manifest)
	route.Get("/offline.html", pwa.Offline)
	route.Get("/opening.html", pwa.Opening)
}
