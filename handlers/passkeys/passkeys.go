// Package passkeys handles password confirmation before someone adds or removes
// a passkey. The Account page lists them.
package passkeys

import (
	"errors"

	"go.laravel.com/hash"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	gopasskeys "github.com/WendellAdriel/laravel-go-passkeys"

	"app/models"
)

type confirmForm struct {
	Password string `json:"password"`
}

func (f *confirmForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Password, rule.Required),
	)
}

// ConfirmPassword records that the user just proved who they are.
func ConfirmPassword(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	attempts := "confirm|" + r.IPNetwork() + "|" + user.AuthIdentifier()
	if _, err := rate.Attempt(r, attempts, rate.PerMinute(5)); err != nil {
		if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			return web.Fail(tooMany.On("password", "Too many attempts. Try again in :seconds seconds."))
		}

		return web.Fail(err)
	}

	input, err := r.Validate[confirmForm]()
	if err != nil {
		return web.Fail(err)
	}
	if !user.HasPassword() {
		return web.Fail(&web.InputError{
			Fields: validation.Errors{{Field: "password", Messages: []string{"This account signs in with single sign-on and has no password."}}},
		})
	}
	if !hash.Check(input.Password, *user.Password) {
		return web.Fail(&web.InputError{
			Fields: validation.Errors{{Field: "password", Messages: []string{"Wrong password."}}},
		})
	}
	if err := rate.Clear(r, attempts); err != nil {
		return web.Fail(err)
	}

	gopasskeys.MarkConfirmed(r)
	if r.ExpectsJSON() {
		return web.JSON(map[string]any{"status": "password-confirmed"})
	}

	return web.Back()
}
