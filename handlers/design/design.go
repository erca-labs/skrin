// Package design serves the component gallery outside production.
package design

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"
)

// Index frames the gallery once per colour scheme.
func Index(*web.Request) *web.Response {
	return inertia.Render("Design/Index", inertia.Props{})
}

func Show(*web.Request) *web.Response {
	return inertia.Render("Design/Show", inertia.Props{})
}
