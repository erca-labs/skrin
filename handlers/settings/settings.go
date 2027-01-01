// Package settings serves the Server tab under Admin: how the server is doing,
// its version, the owner's messages, and single sign-on.
package settings

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/health"
	"app/internal/oidc"
	"app/internal/version"
	"app/models"
	"app/services"
	appSettings "app/settings"
	"app/updates"
)

type oidcForm struct {
	Enabled      bool   `json:"enabled"`
	ProviderName string `json:"provider_name"`
	IssuerURL    string `json:"issuer_url"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	ClearSecret  bool   `json:"clear_secret"`
	RedirectURI  string `json:"redirect_uri"`
	AuthorizeURL string `json:"authorize_url"`
	TokenURL     string `json:"token_url"`
	UserInfoURL  string `json:"userinfo_url"`
	Scopes       string `json:"scopes"`
	AllowSignup  bool   `json:"allow_signup"`
}

func (f *oidcForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ProviderName, rule.Max(80)),
		rule.Field(&f.IssuerURL, rule.Max(500)),
		rule.Field(&f.ClientID, rule.Max(255)),
		rule.Field(&f.ClientSecret, rule.Max(1000)),
		rule.Field(&f.RedirectURI, rule.Max(500)),
		rule.Field(&f.AuthorizeURL, rule.Max(500)),
		rule.Field(&f.TokenURL, rule.Max(500)),
		rule.Field(&f.UserInfoURL, rule.Max(500)),
		rule.Field(&f.Scopes, rule.Max(255)),
	)
}

type testForm struct {
	IssuerURL    string `json:"issuer_url"`
	AuthorizeURL string `json:"authorize_url"`
	TokenURL     string `json:"token_url"`
	UserInfoURL  string `json:"userinfo_url"`
}

// Show renders the Server tab, with problems first. The routes let only the owner in.
func Show(r *web.Request) *web.Response {
	current := models.CurrentUser(r)
	svc := services.From(r)

	now := time.Now()
	status, err := health.Load(r, svc, current.ID, now)
	if err != nil {
		return web.Fail(err)
	}
	_, view, err := appSettings.LoadOIDC(r, svc.OIDC)
	if err != nil {
		return web.Fail(err)
	}
	hook, err := appSettings.LoadWebhook(r)
	if err != nil {
		return web.Fail(err)
	}

	update, err := updates.Load(r, svc.UpdateChecks, now)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Server", inertia.Props{
		"user":     current,
		"status":   status,
		"oidc":     view,
		"messages": hook.View(),
		"version":  version.Label(),
		"update":   update,
	})
}

func UpdateOIDC(r *web.Request) *web.Response {
	current := models.CurrentUser(r)
	if !current.IsOwner() {
		return web.Abort(http.StatusForbidden)
	}

	input, err := r.Validate[oidcForm]()
	if err != nil {
		return web.Fail(err)
	}

	var errs validation.Errors
	checkURL := func(field, raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return
		}
		parsed, err := url.Parse(trimmed)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			errs = append(errs, validation.FieldError{
				Field:    field,
				Messages: []string{"Enter a valid http:// or https:// URL."},
			})
		}
	}

	checkURL("issuer_url", input.IssuerURL)
	checkURL("authorize_url", input.AuthorizeURL)
	checkURL("token_url", input.TokenURL)
	checkURL("userinfo_url", input.UserInfoURL)
	if uri := strings.TrimSpace(input.RedirectURI); uri != "" && !strings.HasPrefix(uri, "/") {
		checkURL("redirect_uri", uri)
	}

	if input.Enabled {
		if strings.TrimSpace(input.ClientID) == "" {
			errs = append(errs, validation.FieldError{
				Field:    "client_id",
				Messages: []string{"Client ID is required when single sign-on is enabled."},
			})
		}
		hasManual := strings.TrimSpace(input.AuthorizeURL) != "" &&
			strings.TrimSpace(input.TokenURL) != "" &&
			strings.TrimSpace(input.UserInfoURL) != ""
		if strings.TrimSpace(input.IssuerURL) == "" && !hasManual {
			errs = append(errs, validation.FieldError{
				Field:    "issuer_url",
				Messages: []string{"Enter your provider issuer URL (for example https://id.example.com)."},
			})
		}
	}

	if len(errs) > 0 {
		return web.Fail(&web.InputError{Fields: errs})
	}

	if err := appSettings.SaveOIDC(r, appSettings.OIDCInput{
		Enabled:      input.Enabled,
		ProviderName: input.ProviderName,
		IssuerURL:    input.IssuerURL,
		ClientID:     input.ClientID,
		ClientSecret: input.ClientSecret,
		ClearSecret:  input.ClearSecret,
		RedirectURI:  input.RedirectURI,
		AuthorizeURL: input.AuthorizeURL,
		TokenURL:     input.TokenURL,
		UserInfoURL:  input.UserInfoURL,
		Scopes:       input.Scopes,
		AllowSignup:  input.AllowSignup,
	}); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("admin")
}

func TestOIDC(r *web.Request) *web.Response {
	current := models.CurrentUser(r)
	if !current.IsOwner() {
		return web.Abort(http.StatusForbidden)
	}

	input, err := r.Bind[testForm]()
	if err != nil {
		return web.JSON(map[string]any{"ok": false, "error": "Invalid request."}).WithStatus(http.StatusBadRequest)
	}

	client := oidc.New(oidc.Config{
		IssuerURL:    input.IssuerURL,
		ClientID:     "probe",
		AuthorizeURL: input.AuthorizeURL,
		TokenURL:     input.TokenURL,
		UserInfoURL:  input.UserInfoURL,
	})
	if err := client.Discover(r); err != nil {
		return web.JSON(map[string]any{
			"ok":    false,
			"error": "Could not reach the discovery document at that issuer URL. Check the address and try again.",
		}).WithStatus(http.StatusBadGateway)
	}

	return web.JSON(map[string]any{
		"ok":      true,
		"message": "Connected to provider discovery endpoint.",
	})
}
