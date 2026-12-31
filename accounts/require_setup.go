package accounts

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/web"

	"app/models"
)

// RequireSetup redirects every visitor to /setup until the owner account exists.
type RequireSetup struct{}

func (RequireSetup) Handle(r *web.Request, next web.Next) *web.Response {
	if auth.Check(r) {
		return next(r)
	}

	exists, err := HasOwner(r)
	if err != nil {
		return web.Fail(err)
	}
	if !exists {
		return web.RedirectRoute("setup")
	}

	return next(r)
}

// RequireOwner lets only the server's owner through. Everyone else gets 403.
type RequireOwner struct{}

func (RequireOwner) Handle(r *web.Request, next web.Next) *web.Response {
	if user := models.CurrentUser(r); user == nil || !user.IsOwner() {
		return web.Abort(http.StatusForbidden)
	}

	return next(r)
}
