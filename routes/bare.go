package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/assets"
	"app/handlers/status"
)

// Bare registers stateless endpoints that need no session, CSRF, or URL prefix.
func Bare(route *routing.Router, _ *config.Config) {
	route.Get("/ready", status.Ready)
	route.Get("/build/assets/{file}", assets.Show)
}
