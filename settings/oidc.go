// Package settings stores owner-managed instance settings in SQLite with
// encrypted secrets and environment-variable fallback.
package settings

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/internal/oidc"
	"app/models"
)

const (
	oidcConfigKey = "oidc"
	oidcSecretKey = "oidc_client_secret"
)

// OIDCSource describes where the active OIDC configuration came from.
const (
	SourceNone     = "none"
	SourceEnv      = "environment"
	SourceDatabase = "database"
)

type storedOIDC struct {
	Enabled      bool   `json:"enabled"`
	ProviderName string `json:"provider_name"`
	IssuerURL    string `json:"issuer_url"`
	ClientID     string `json:"client_id"`
	RedirectURI  string `json:"redirect_uri"`
	AuthorizeURL string `json:"authorize_url"`
	TokenURL     string `json:"token_url"`
	UserInfoURL  string `json:"userinfo_url"`
	Scopes       string `json:"scopes"`
	AllowSignup  bool   `json:"allow_signup"`
}

// OIDCView is the secret-free view of OIDC settings sent to the Server tab.
type OIDCView struct {
	Source       string `json:"source"`
	Enabled      bool   `json:"enabled"`
	ProviderName string `json:"provider_name"`
	IssuerURL    string `json:"issuer_url"`
	ClientID     string `json:"client_id"`
	HasSecret    bool   `json:"has_secret"`
	RedirectURI  string `json:"redirect_uri"`
	AuthorizeURL string `json:"authorize_url"`
	TokenURL     string `json:"token_url"`
	UserInfoURL  string `json:"userinfo_url"`
	Scopes       string `json:"scopes"`
	AllowSignup  bool   `json:"allow_signup"`
}

// OIDCInput holds updated OIDC settings submitted from the Server tab.
type OIDCInput struct {
	Enabled      bool
	ProviderName string
	IssuerURL    string
	ClientID     string
	ClientSecret string
	ClearSecret  bool
	RedirectURI  string
	AuthorizeURL string
	TokenURL     string
	UserInfoURL  string
	Scopes       string
	AllowSignup  bool
}

// ResolveOIDC returns the active OIDC client (DB settings take precedence over env fallback).
func ResolveOIDC(ctx context.Context, fallback *oidc.Client) *oidc.Client {
	client, _, err := LoadOIDC(ctx, fallback)
	if err != nil {
		return oidc.New(oidc.Config{})
	}

	return client
}

// LoadOIDC returns both the active OIDC client and its secret-free view for the Settings UI.
func LoadOIDC(ctx context.Context, fallback *oidc.Client) (*oidc.Client, OIDCView, error) {
	row, err := model.Query[models.Setting]().WhereEq("key", oidcConfigKey).First(ctx)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return fallback, viewFromFallback(fallback), nil
		}

		return oidc.New(oidc.Config{}), OIDCView{Source: SourceNone}, err
	}

	var stored storedOIDC
	if err := json.Unmarshal([]byte(row.Value), &stored); err != nil {
		return oidc.New(oidc.Config{}), OIDCView{Source: SourceDatabase}, err
	}

	secret, hasSecret, err := readEncryptedSecret(ctx, oidcSecretKey)
	if err != nil {
		return oidc.New(oidc.Config{}), OIDCView{Source: SourceDatabase}, err
	}

	view := OIDCView{
		Source:       SourceDatabase,
		Enabled:      stored.Enabled,
		ProviderName: stored.ProviderName,
		IssuerURL:    stored.IssuerURL,
		ClientID:     stored.ClientID,
		HasSecret:    hasSecret,
		RedirectURI:  stored.RedirectURI,
		AuthorizeURL: stored.AuthorizeURL,
		TokenURL:     stored.TokenURL,
		UserInfoURL:  stored.UserInfoURL,
		Scopes:       stored.Scopes,
		AllowSignup:  stored.AllowSignup,
	}

	if !stored.Enabled {
		return oidc.New(oidc.Config{}), view, nil
	}

	return oidc.New(oidc.Config{
		ProviderName: stored.ProviderName,
		IssuerURL:    stored.IssuerURL,
		ClientID:     stored.ClientID,
		ClientSecret: secret,
		RedirectURI:  stored.RedirectURI,
		AuthorizeURL: stored.AuthorizeURL,
		TokenURL:     stored.TokenURL,
		UserInfoURL:  stored.UserInfoURL,
		Scopes:       parseScopes(stored.Scopes),
		AllowSignup:  stored.AllowSignup,
	}), view, nil
}

// SaveOIDC persists OIDC configuration in SQLite, encrypting the client secret when provided.
func SaveOIDC(ctx context.Context, input OIDCInput) error {
	stored := storedOIDC{
		Enabled:      input.Enabled,
		ProviderName: strings.TrimSpace(input.ProviderName),
		IssuerURL:    strings.TrimRight(strings.TrimSpace(input.IssuerURL), "/"),
		ClientID:     strings.TrimSpace(input.ClientID),
		RedirectURI:  strings.TrimSpace(input.RedirectURI),
		AuthorizeURL: strings.TrimSpace(input.AuthorizeURL),
		TokenURL:     strings.TrimSpace(input.TokenURL),
		UserInfoURL:  strings.TrimSpace(input.UserInfoURL),
		Scopes:       strings.Join(parseScopes(input.Scopes), " "),
		AllowSignup:  input.AllowSignup,
	}
	if stored.ProviderName == "" {
		stored.ProviderName = "Pocket ID"
	}

	encoded, err := json.Marshal(stored)
	if err != nil {
		return err
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := upsertSetting(ctx, oidcConfigKey, string(encoded)); err != nil {
			return err
		}

		if input.ClearSecret {
			return deleteSetting(ctx, oidcSecretKey)
		}
		if secret := strings.TrimSpace(input.ClientSecret); secret != "" {
			encrypted, err := crypt.EncryptString(ctx, secret)
			if err != nil {
				return err
			}

			return upsertSetting(ctx, oidcSecretKey, encrypted)
		}

		return nil
	})
}

func viewFromFallback(fallback *oidc.Client) OIDCView {
	if fallback == nil {
		return OIDCView{
			Source:       SourceNone,
			ProviderName: "Pocket ID",
			Scopes:       "openid profile email",
			AllowSignup:  true,
		}
	}

	cfg := fallback.Config()
	source := SourceNone
	if fallback.Enabled() {
		source = SourceEnv
	}
	providerName := cfg.ProviderName
	if providerName == "" || providerName == "Single sign-on" {
		providerName = "Pocket ID"
	}
	scopes := strings.Join(cfg.Scopes, " ")
	if scopes == "" {
		scopes = "openid profile email"
	}

	return OIDCView{
		Source:       source,
		Enabled:      fallback.Enabled(),
		ProviderName: providerName,
		IssuerURL:    cfg.IssuerURL,
		ClientID:     cfg.ClientID,
		HasSecret:    fallback.HasSecret(),
		RedirectURI:  cfg.RedirectURI,
		AuthorizeURL: cfg.AuthorizeURL,
		TokenURL:     cfg.TokenURL,
		UserInfoURL:  cfg.UserInfoURL,
		Scopes:       scopes,
		AllowSignup:  cfg.AllowSignup,
	}
}

func parseScopes(raw string) []string {
	var out []string
	for _, s := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ' ' || r == ','
	}) {
		if s != "" {
			out = append(out, s)
		}
	}

	return out
}

func readEncryptedSecret(ctx context.Context, key string) (string, bool, error) {
	row, err := model.Query[models.Setting]().WhereEq("key", key).First(ctx)
	if err != nil {
		if _, ok := errors.AsType[*db.NotFoundError](err); ok {
			return "", false, nil
		}

		return "", false, err
	}
	if row.Value == "" {
		return "", false, nil
	}

	plain, err := crypt.DecryptString(ctx, row.Value)
	if err != nil {
		return "", true, err
	}

	return plain, plain != "", nil
}

func upsertSetting(ctx context.Context, key, value string) error {
	existing, err := model.Query[models.Setting]().WhereEq("key", key).First(ctx)
	if err == nil {
		return model.Update(ctx, &existing, db.Values{"value": value})
	}
	if _, ok := errors.AsType[*db.NotFoundError](err); !ok {
		return err
	}

	row := models.Setting{Key: key, Value: value}
	return model.Create(ctx, &row)
}

func deleteSetting(ctx context.Context, key string) error {
	_, err := db.Table("settings").WhereEq("key", key).Delete(ctx)
	return err
}
