// Package sessions handles household email/password sign-in and sign-out.
package sessions

import (
	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	passkeys "github.com/WendellAdriel/laravel-go-passkeys"

	"app/accounts"
	"app/handlers/oauth"
	"app/models"
	"app/services"
)

type form struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (f *form) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email),
		rule.Field(&f.Password, rule.Required),
	)
}

func Create(r *web.Request) *web.Response {
	authError, _ := r.Session().Value[string]("auth_error")
	if authError != "" {
		r.Session().Forget("auth_error")
	}

	props := inertia.Props{"authError": authError}
	for k, v := range oauth.Props(r) {
		props[k] = v
	}

	return inertia.Render("SignIn", props)
}

func Store(r *web.Request) *web.Response {
	input, err := r.Validate[form]()
	if err != nil {
		return web.Fail(err)
	}

	user, err := accounts.Authenticate(r, input.Email, input.Password)
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Login(r, user, false); err != nil {
		return web.Fail(err)
	}
	passkeys.MarkConfirmed(r)

	return auth.RedirectIntended("/")
}

func Destroy(r *web.Request) *web.Response {
	current := models.CurrentUser(r)
	sessionID := r.Session().ID()
	if err := auth.LogoutCurrentDevice(r); err != nil {
		return web.Fail(err)
	}
	if current != nil {
		services.From(r).PublishSessionRevoked(current.ID, sessionID)
	}

	return web.RedirectRoute("login")
}
