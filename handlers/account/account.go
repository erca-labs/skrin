// Package account lets people change their own email and password, see their
// passkeys, and see and end the sessions they're signed in with.
package account

import (
	"errors"
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	gopasskeys "github.com/WendellAdriel/laravel-go-passkeys"

	"app/accounts"
	"app/models"
	"app/services"
	"app/settings"
)

// confirmedKey is the session key in which passkey confirmation, password
// sign-in and single sign-on record when the user last proved who they are.
const confirmedKey = "auth.password_confirmed_at"

// rememberCookie is the framework's remember-me cookie.
const rememberCookie = "remember_web"

type emailForm struct {
	Email           string `json:"email"`
	CurrentPassword string `json:"current_password"`
}

func (f *emailForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(255)),
	)
}

type passwordForm struct {
	CurrentPassword string `json:"current_password"`
	Password        string `json:"password"`
}

func (f *passwordForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Password, rule.Required, rule.Min(accounts.MinPassword).Message("Use at least :min characters."), hash.Password),
	)
}

func Show(r *web.Request) *web.Response {
	user := models.CurrentUser(r)

	sessions, err := accounts.ListSessions(r, user.ID, accounts.ThisDevice{
		ID:        r.Session().ID(),
		UserAgent: r.UserAgent(),
		IPAddress: r.IP(),
	})
	if err != nil {
		return web.Fail(err)
	}
	passkeys, err := gopasskeys.From[models.User](r).List(r, user)
	if err != nil {
		return web.Fail(err)
	}

	var sso any
	if client := settings.ResolveOIDC(r, services.From(r).OIDC); client.Enabled() && user.Provider != nil {
		sso = map[string]any{"name": client.ProviderName()}
	}

	notice, _ := r.Session().Pull[string]("account_notice")

	return inertia.Render("Account", inertia.Props{
		"user":        user,
		"email":       user.Email,
		"hasPassword": user.HasPassword(),
		"passkeys":    passkeys,
		"confirmed":   recentlyConfirmed(r),
		"oidc":        sso,
		"minPassword": accounts.MinPassword,
		"sessions":    sessions,
		"notice":      notice,
	})
}

func UpdateEmail(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	input, err := r.Validate[emailForm]()
	if err != nil {
		return web.Fail(err)
	}
	if res := confirm(r, user, input.CurrentPassword); res != nil {
		return res
	}

	if err := accounts.ChangeEmail(r, user, input.Email); err != nil {
		if errors.Is(err, accounts.ErrEmailTaken) {
			return web.Fail(invalid("email", "Another account already uses this email."))
		}

		return web.Fail(err)
	}

	r.Session().Flash("account_notice", "Email saved.")

	return web.RedirectRoute("account")
}

func UpdatePassword(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	input, err := r.Validate[passwordForm]()
	if err != nil {
		return web.Fail(err)
	}
	if res := confirm(r, user, input.CurrentPassword); res != nil {
		return res
	}

	had := user.HasPassword()
	oldSessionID := r.Session().ID()
	// The new password's fingerprint keeps this session and its remember
	// cookie, and ends every other session and remember cookie.
	if err := auth.UpdatePassword(r, input.Password); err != nil {
		return web.Fail(err)
	}
	newSessionID := r.Session().ID()
	svc := services.From(r)
	if svc.Realtime != nil {
		svc.Realtime.RebindSession(user.ID, oldSessionID, newSessionID)
	}
	svc.PublishOtherSessionsRevoked(user.ID, newSessionID)

	if err := accounts.RevokeResetLinksOf(r, user.ID); err != nil {
		return web.Fail(err)
	}

	if had {
		r.Session().Flash("account_notice", "Password changed. You're signed out everywhere else.")
	} else {
		r.Session().Flash("account_notice", "Password set. You're signed out everywhere else.")
	}

	return web.RedirectRoute("account")
}

// DestroySession signs the user out of one of their other sessions.
func DestroySession(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	id, err := accounts.FindSession(r, user.ID, r.Session().ID(), r.PathValue("session"))
	if err != nil {
		return web.Fail(err)
	}
	if id == "" {
		return web.Abort(http.StatusNotFound)
	}

	if err := accounts.DestroySession(r, user.ID, id); err != nil {
		return web.Fail(err)
	}
	services.From(r).PublishSessionRevoked(user.ID, id)
	if err := forgetRememberCookies(r, user); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("account")
}

// DestroyOtherSessions signs the user out everywhere but here.
func DestroyOtherSessions(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := accounts.DestroyOtherSessionsOf(r, user.ID, r.Session().ID()); err != nil {
		return web.Fail(err)
	}
	services.From(r).PublishOtherSessionsRevoked(user.ID, r.Session().ID())
	if err := forgetRememberCookies(r, user); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("account")
}

// forgetRememberCookies ends every remember cookie of the user. The framework
// keeps one remember token per user, shared by all their devices, so the only
// way to stop the cookie of the session just ended is a new token. This
// device gets a fresh cookie with it when it had one, so only the others have
// to sign in again once their session runs out.
func forgetRememberCookies(r *web.Request, user *models.User) error {
	if err := accounts.RotateRememberToken(r, user); err != nil {
		return err
	}
	if _, err := r.Cookie(rememberCookie); err != nil {
		return nil
	}

	return auth.Login(r, user, true)
}

// confirm checks that the user just proved who they are: with their current
// password when they have one, which is rate limited, or else with a passkey
// or single sign-on in the last few minutes. It returns nil when they did.
func confirm(r *web.Request, user *models.User, password string) *web.Response {
	if !user.HasPassword() {
		if recentlyConfirmed(r) {
			return nil
		}

		return web.Fail(invalid("confirm", "Confirm it's you with a passkey or single sign-on first."))
	}

	attempts := "confirm|" + r.IPNetwork() + "|" + user.AuthIdentifier()
	if _, err := rate.Attempt(r, attempts, rate.PerMinute(5)); err != nil {
		if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			return web.Fail(tooMany.On("current_password", "Too many attempts. Try again in :seconds seconds."))
		}

		return web.Fail(err)
	}
	if password == "" {
		return web.Fail(invalid("current_password", "Enter your current password."))
	}
	if !hash.Check(password, *user.Password) {
		return web.Fail(invalid("current_password", "Wrong password."))
	}
	if err := rate.Clear(r, attempts); err != nil {
		return web.Fail(err)
	}

	return nil
}

func recentlyConfirmed(r *web.Request) bool {
	at, ok := r.Session().Value[int64](confirmedKey)

	return ok && date.Now(r).Unix()-at <= int64(accounts.ConfirmWindow.Seconds())
}

func invalid(field, message string) error {
	return &web.InputError{Fields: validation.Errors{{Field: field, Messages: []string{message}}}}
}
