// Package setup handles first-run owner creation.
package setup

import (
	"errors"
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	passkeys "github.com/WendellAdriel/laravel-go-passkeys"

	"app/accounts"
	"app/handlers/oauth"
	"app/services"
)

type form struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (f *form) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(255)),
		rule.Field(&f.Password, rule.Required, rule.Min(accounts.MinPassword).Message("Use at least :min characters."), hash.Password),
	)
}

func Create(r *web.Request) *web.Response {
	exists, err := accounts.HasOwner(r)
	if err != nil {
		return web.Fail(err)
	}
	if exists {
		return web.Abort(http.StatusNotFound)
	}

	authError, _ := r.Session().Value[string]("auth_error")
	if authError != "" {
		r.Session().Forget("auth_error")
	}

	props := inertia.Props{
		"minPassword": accounts.MinPassword,
		"authError":   authError,
	}
	for k, v := range oauth.Props(r) {
		props[k] = v
	}

	return inertia.Render("Setup", props)
}

func Store(r *web.Request) *web.Response {
	exists, err := accounts.HasOwner(r)
	if err != nil {
		return web.Fail(err)
	}
	if exists {
		return web.Abort(http.StatusNotFound)
	}

	input, err := r.Validate[form]()
	if err != nil {
		return web.Fail(err)
	}

	user, err := accounts.CreateOwner(r, services.From(r).Box, input.Name, input.Email, input.Password)
	if errors.Is(err, accounts.ErrOwnerExists) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	if err := auth.Login(r, user, false); err != nil {
		return web.Fail(err)
	}
	passkeys.MarkConfirmed(r)

	return web.Redirect("/")
}
