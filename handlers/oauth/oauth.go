// Package oauth handles OAuth 2.0 / OIDC redirects and callbacks for Pocket ID
// and compatible identity providers.
package oauth

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/urls"
	"go.laravel.com/web"

	passkeys "github.com/WendellAdriel/laravel-go-passkeys"

	"app/accounts"
	"app/internal/oidc"
	"app/models"
	"app/services"
	"app/settings"
)

const (
	sessionKey = "_oidc_pending"
	// confirmKey holds the ID of a signed-in user who went to the provider
	// to confirm who they are, rather than to sign in.
	confirmKey = "_oidc_confirm"
)

// Props returns shared Inertia props describing the optional OIDC provider.
func Props(r *web.Request) map[string]any {
	client := settings.ResolveOIDC(r, services.From(r).OIDC)
	if !client.Enabled() {
		return map[string]any{
			"oidc": nil,
		}
	}

	return map[string]any{
		"oidc": map[string]any{
			"name":        client.ProviderName(),
			"allowSignup": client.AllowSignup(),
		},
	}
}

// Redirect starts an OIDC authorization code + PKCE flow.
func Redirect(r *web.Request) *web.Response {
	client := settings.ResolveOIDC(r, services.From(r).OIDC)
	if !client.Enabled() {
		return web.Abort(http.StatusNotFound)
	}

	inviteToken := strings.TrimSpace(r.URL.Query().Get("invite"))
	if inviteToken != "" {
		if _, err := accounts.FindActiveInvite(r, inviteToken); err != nil {
			return redirectWithError(r, "This invite link is invalid or expired.", "")
		}
	}

	callbackURL := resolveCallbackURL(r, client)
	pending, authorizeURL, err := client.Start(r, callbackURL, inviteToken)
	if err != nil {
		return redirectWithError(r, "Could not start sign-in with "+client.ProviderName()+". Check the server OIDC configuration.", inviteToken)
	}

	r.Session().Put(sessionKey, pending)

	return inertia.Location(authorizeURL)
}

// Confirm sends a signed-in user who has single sign-on to the provider to
// confirm who they are, before they change their email or set a password.
func Confirm(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	client := settings.ResolveOIDC(r, services.From(r).OIDC)
	if !client.Enabled() || user.Provider == nil || *user.Provider != oidc.ProviderKey || user.ProviderID == nil {
		return web.Abort(http.StatusNotFound)
	}

	pending, authorizeURL, err := client.Start(r, resolveCallbackURL(r, client), "")
	if err != nil {
		r.Session().Flash("account_notice", "Could not reach "+client.ProviderName()+". Try again later.")
		return web.RedirectRoute("account")
	}

	r.Session().Put(sessionKey, pending)
	r.Session().Put(confirmKey, user.ID)

	return inertia.Location(authorizeURL)
}

// Callback validates the provider callback, creates or links the account, and signs the user in.
func Callback(r *web.Request) *web.Response {
	client := settings.ResolveOIDC(r, services.From(r).OIDC)
	if !client.Enabled() {
		return web.Abort(http.StatusNotFound)
	}
	if user := models.CurrentUser(r); user != nil {
		return confirmed(r, client, user)
	}
	r.Session().Forget(confirmKey)

	pending, ok := r.Session().Value[oidc.PendingLogin](sessionKey)
	query := r.URL.Query()
	if !ok || subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(pending.State)) != 1 {
		r.Session().Forget(sessionKey)
		return redirectWithError(r, "Sign-in expired. Please try again.", "")
	}
	r.Session().Forget(sessionKey)

	if errParam := query.Get("error"); errParam != "" {
		if errParam == "access_denied" {
			return redirectWithError(r, "Sign-in was cancelled.", pending.InviteToken)
		}

		return redirectWithError(r, "Could not complete sign-in with "+client.ProviderName()+". Try again.", pending.InviteToken)
	}

	code := strings.TrimSpace(query.Get("code"))
	if code == "" {
		return redirectWithError(r, "Sign-in response was missing a code. Please try again.", pending.InviteToken)
	}

	profile, err := client.Exchange(r, pending, code)
	if err != nil {
		return redirectWithError(r, "Could not verify your sign-in with "+client.ProviderName()+". Try again.", pending.InviteToken)
	}

	res, err := accounts.AuthenticateOIDC(r, services.From(r).Box, profile, client.AllowSignup(), pending.InviteToken)
	if err != nil {
		switch {
		case errors.Is(err, accounts.ErrOIDCEmailMissing):
			return redirectWithError(r, client.ProviderName()+" did not share an email address for your account.", pending.InviteToken)
		case errors.Is(err, accounts.ErrOIDCEmailNotVerified):
			return redirectWithError(r, "Your email address must be verified by "+client.ProviderName()+" to link this account.", pending.InviteToken)
		case errors.Is(err, accounts.ErrOIDCSignupDisabled):
			return redirectWithError(r, "No Skrin account matches this login. Ask the server owner for an invite.", pending.InviteToken)
		case errors.Is(err, accounts.ErrOIDCInviteMismatch):
			return redirectWithError(r, "This invite link is for a different email address.", pending.InviteToken)
		case errors.Is(err, accounts.ErrOIDCAccountConflict):
			return redirectWithError(r, "An account with this email is already linked to another sign-in.", pending.InviteToken)
		case errors.Is(err, accounts.ErrAccountBlocked):
			return redirectWithError(r, accounts.BlockedMessage, "")
		case errors.Is(err, accounts.ErrInvalidInvite):
			return redirectWithError(r, "This invite link is invalid or expired.", "")
		default:
			return web.Fail(err)
		}
	}

	if err := auth.Login(r, res.User, true); err != nil {
		return web.Fail(err)
	}
	passkeys.MarkConfirmed(r)

	if res.InviteFolderID != nil {
		services.From(r).NotifyAgentUsers(res.User.ID)
		return web.Redirect(fmt.Sprintf("/folders/%d", *res.InviteFolderID))
	}

	return auth.RedirectIntended("/")
}

// confirmed finishes a signed-in user's trip to the provider from Confirm. The
// provider must vouch for the same account the user is signed in to.
func confirmed(r *web.Request, client *oidc.Client, user *models.User) *web.Response {
	confirmID, wanted := r.Session().Pull[int64](confirmKey)
	if !wanted || confirmID != user.ID {
		// Signed-in visitors don't sign in again, as on the other guest pages.
		r.Session().Forget(sessionKey)
		return web.RedirectRoute("home")
	}

	fail := func(message string) *web.Response {
		r.Session().Flash("account_notice", message)
		return web.RedirectRoute("account")
	}

	pending, ok := r.Session().Pull[oidc.PendingLogin](sessionKey)
	query := r.URL.Query()
	if !ok || subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(pending.State)) != 1 {
		return fail("Confirmation expired. Try again.")
	}
	if query.Get("error") != "" {
		return fail("Confirmation with " + client.ProviderName() + " was cancelled.")
	}
	code := strings.TrimSpace(query.Get("code"))
	if code == "" {
		return fail("Could not confirm with " + client.ProviderName() + ". Try again.")
	}

	profile, err := client.Exchange(r, pending, code)
	if err != nil {
		return fail("Could not confirm with " + client.ProviderName() + ". Try again.")
	}
	if user.Provider == nil || *user.Provider != oidc.ProviderKey || user.ProviderID == nil ||
		subtle.ConstantTimeCompare([]byte(profile.ID), []byte(*user.ProviderID)) != 1 {
		return fail("That " + client.ProviderName() + " account is not the one linked to you. Nothing was confirmed.")
	}

	passkeys.MarkConfirmed(r)
	r.Session().Flash("account_notice", "Confirmed. You can change your email or set a password now.")

	return web.RedirectRoute("account")
}

func resolveCallbackURL(r *web.Request, client *oidc.Client) string {
	if uri := client.RedirectURI(); uri != "" {
		return urls.To(r, uri)
	}

	return urls.To(r, "/auth/oidc/callback")
}

func redirectWithError(r *web.Request, message, inviteToken string) *web.Response {
	r.Session().Flash("auth_error", message)

	if inviteToken != "" {
		return web.Redirect("/invites/" + inviteToken)
	}

	hasOwner, err := accounts.HasOwner(r)
	if err == nil && !hasOwner {
		return web.RedirectRoute("setup")
	}

	return web.RedirectRoute("login")
}
