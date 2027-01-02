// Package resets serves the public page where a reset link sets a new password.
package resets

import (
	"errors"
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	passkeys "github.com/WendellAdriel/laravel-go-passkeys"

	"app/accounts"
	"app/services"
)

type form struct {
	Password string `json:"password"`
}

func (f *form) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Password, rule.Required, rule.Min(accounts.MinPassword).Message("Use at least :min characters."), hash.Password),
	)
}

func Show(r *web.Request) *web.Response {
	token := r.PathValue("token")
	_, user, err := accounts.FindActiveResetLink(r, token)
	if errors.Is(err, accounts.ErrInvalidResetLink) {
		// Only links that don't work count, so opening a real one again is fine.
		if res := throttle(r, ""); res != nil {
			return res
		}

		return inertia.Render("ResetPassword", inertia.Props{"valid": false})
	}
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("ResetPassword", inertia.Props{
		"valid":       true,
		"token":       token,
		"name":        user.Name,
		"email":       user.Email,
		"minPassword": accounts.MinPassword,
	})
}

func Store(r *web.Request) *web.Response {
	if res := throttle(r, "password"); res != nil {
		return res
	}

	token := r.PathValue("token")
	input, err := r.Validate[form]()
	if err != nil {
		return web.Fail(err)
	}

	user, err := accounts.ResetPassword(r, token, input.Password)
	if errors.Is(err, accounts.ErrInvalidResetLink) {
		return web.Redirect("/reset/" + token)
	}
	if err != nil {
		return web.Fail(err)
	}

	if err := auth.Login(r, user, false); err != nil {
		return web.Fail(err)
	}
	services.From(r).PublishOtherSessionsRevoked(user.ID, r.Session().ID())
	passkeys.MarkConfirmed(r)
	r.Session().Flash("account_notice", "Your new password is set, and every other device is signed out. Paired Macs keep syncing: remove any you don't recognise in Devices.")

	return web.RedirectRoute("account")
}

// throttle limits how often one network may open or use reset links, so
// nobody can guess them. A form gets the message on field, and a page load
// a plain 429.
func throttle(r *web.Request, field string) *web.Response {
	if _, err := rate.Attempt(r, "reset|"+r.IPNetwork(), rate.PerMinute(10)); err != nil {
		if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			if field == "" {
				return web.Abort(http.StatusTooManyRequests)
			}

			return web.Fail(tooMany.On(field, "Too many attempts. Try again in :seconds seconds."))
		}

		return web.Fail(err)
	}

	return nil
}
