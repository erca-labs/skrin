// Package oidc implements OpenID Connect / OAuth 2.0 authorization code login
// with PKCE (S256), state verification, and lazy discovery for Pocket ID and
// other standard OIDC providers.
package oidc

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	// ProviderKey is the value stored in users.provider for OIDC accounts.
	ProviderKey = "oidc"

	defaultProviderName = "Single sign-on"
	maxResponseBytes    = 1 << 20
	discoveryTTL        = 1 * time.Hour
)

var (
	// ErrNotConfigured is returned when OIDC environment variables are missing.
	ErrNotConfigured = errors.New("oidc: provider is not configured")
	// ErrDenied is returned when the user cancels login at the provider.
	ErrDenied = errors.New("oidc: login was cancelled")
	// ErrInvalidState is returned when the callback state does not match the session.
	ErrInvalidState = errors.New("oidc: invalid or expired login state")
)

// Config holds runtime configuration for the optional OIDC provider.
type Config struct {
	ProviderName string
	IssuerURL    string
	ClientID     string
	ClientSecret string
	RedirectURI  string
	AuthorizeURL string
	TokenURL     string
	UserInfoURL  string
	Scopes       []string
	AllowSignup  bool
}

// Profile holds normalized identity claims returned by the OIDC provider.
type Profile struct {
	ID            string
	Name          string
	Nickname      string
	Email         string
	EmailVerified bool
}

// VerifiedEmail returns Email when the provider marked it verified.
func (p *Profile) VerifiedEmail() string {
	if !p.EmailVerified {
		return ""
	}

	return p.Email
}

// PendingLogin stores PKCE and CSRF state in the session during the redirect round-trip.
type PendingLogin struct {
	State       string `json:"state"`
	Verifier    string `json:"verifier"`
	CallbackURL string `json:"callback_url"`
	InviteToken string `json:"invite_token,omitempty"`
}

type endpoints struct {
	AuthorizeURL string `json:"authorization_endpoint"`
	TokenURL     string `json:"token_endpoint"`
	UserInfoURL  string `json:"userinfo_endpoint"`
}

// Client performs OAuth 2.0 / OIDC flows using lazy discovery or explicit endpoint URLs.
type Client struct {
	cfg        Config
	httpClient *http.Client

	mu           sync.Mutex
	cached       endpoints
	cachedExpiry time.Time
}

// New returns a Client configured from cfg. If ProviderName or Scopes are empty,
// calm defaults are applied. No network calls happen during construction.
func New(cfg Config) *Client {
	cfg.ProviderName = strings.TrimSpace(cfg.ProviderName)
	if cfg.ProviderName == "" {
		cfg.ProviderName = defaultProviderName
	}
	cfg.IssuerURL = strings.TrimRight(strings.TrimSpace(cfg.IssuerURL), "/")
	cfg.ClientID = strings.TrimSpace(cfg.ClientID)
	cfg.ClientSecret = strings.TrimSpace(cfg.ClientSecret)
	cfg.RedirectURI = strings.TrimSpace(cfg.RedirectURI)
	cfg.AuthorizeURL = strings.TrimSpace(cfg.AuthorizeURL)
	cfg.TokenURL = strings.TrimSpace(cfg.TokenURL)
	cfg.UserInfoURL = strings.TrimSpace(cfg.UserInfoURL)
	if len(cfg.Scopes) == 0 {
		cfg.Scopes = []string{"openid", "profile", "email"}
	}

	return &Client{
		cfg:        cfg,
		httpClient: &http.Client{Timeout: 15 * time.Second},
	}
}

// Config returns a copy of the client's configuration without its secret.
func (c *Client) Config() Config {
	if c == nil {
		return Config{}
	}

	out := c.cfg
	out.ClientSecret = ""
	if len(c.cfg.Scopes) > 0 {
		out.Scopes = append([]string(nil), c.cfg.Scopes...)
	}

	return out
}

// HasSecret reports whether a client secret is configured.
func (c *Client) HasSecret() bool {
	return c != nil && c.cfg.ClientSecret != ""
}

// Discover fetches the OpenID Connect discovery document live (bypassing cache)
// to verify the issuer URL and required endpoints.
func (c *Client) Discover(ctx context.Context) error {
	if c.cfg.AuthorizeURL != "" && c.cfg.TokenURL != "" && c.cfg.UserInfoURL != "" {
		return nil
	}
	if c.cfg.IssuerURL == "" {
		return ErrNotConfigured
	}

	c.mu.Lock()
	c.cachedExpiry = time.Time{}
	c.mu.Unlock()

	_, err := c.resolveEndpoints(ctx)
	return err
}

// Enabled reports whether enough configuration exists to offer OIDC login.
func (c *Client) Enabled() bool {
	if c == nil || c.cfg.ClientID == "" {
		return false
	}
	if c.cfg.IssuerURL != "" {
		return true
	}

	return c.cfg.AuthorizeURL != "" && c.cfg.TokenURL != "" && c.cfg.UserInfoURL != ""
}

// ProviderName returns the human-readable button label name (e.g. "Pocket ID").
func (c *Client) ProviderName() string {
	if c == nil || c.cfg.ProviderName == "" {
		return defaultProviderName
	}

	return c.cfg.ProviderName
}

// AllowSignup reports whether unknown OIDC users may create accounts automatically.
func (c *Client) AllowSignup() bool {
	return c != nil && c.cfg.AllowSignup
}

// RedirectURI returns the configured redirect URI override, if any.
func (c *Client) RedirectURI() string {
	if c == nil {
		return ""
	}

	return c.cfg.RedirectURI
}

// SetHTTPClient overrides the outbound HTTP client (intended for tests).
func (c *Client) SetHTTPClient(client *http.Client) {
	if client != nil {
		c.httpClient = client
	}
}

// Start creates a fresh PendingLogin and builds the provider authorization URL.
func (c *Client) Start(ctx context.Context, callbackURL, inviteToken string) (PendingLogin, string, error) {
	if !c.Enabled() {
		return PendingLogin{}, "", ErrNotConfigured
	}

	ep, err := c.resolveEndpoints(ctx)
	if err != nil {
		return PendingLogin{}, "", err
	}

	state, err := randomToken(24)
	if err != nil {
		return PendingLogin{}, "", err
	}
	verifier, err := randomToken(32)
	if err != nil {
		return PendingLogin{}, "", err
	}

	authorize, err := url.Parse(ep.AuthorizeURL)
	if err != nil {
		return PendingLogin{}, "", fmt.Errorf("oidc: invalid authorization endpoint: %w", err)
	}

	challenge := sha256.Sum256([]byte(verifier))
	query := authorize.Query()
	query.Set("client_id", c.cfg.ClientID)
	query.Set("redirect_uri", callbackURL)
	query.Set("response_type", "code")
	query.Set("scope", strings.Join(c.cfg.Scopes, " "))
	query.Set("state", state)
	query.Set("code_challenge", base64.RawURLEncoding.EncodeToString(challenge[:]))
	query.Set("code_challenge_method", "S256")
	authorize.RawQuery = query.Encode()

	login := PendingLogin{
		State:       state,
		Verifier:    verifier,
		CallbackURL: callbackURL,
		InviteToken: inviteToken,
	}

	return login, authorize.String(), nil
}

// Exchange trades an authorization code for tokens and loads the user's profile
// from the OIDC userinfo endpoint.
func (c *Client) Exchange(ctx context.Context, login PendingLogin, code string) (*Profile, error) {
	if !c.Enabled() {
		return nil, ErrNotConfigured
	}

	ep, err := c.resolveEndpoints(ctx)
	if err != nil {
		return nil, err
	}

	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {login.CallbackURL},
		"code_verifier": {login.Verifier},
		"client_id":     {c.cfg.ClientID},
	}
	if c.cfg.ClientSecret != "" {
		form.Set("client_secret", c.cfg.ClientSecret)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("oidc: invalid token endpoint: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	status, body, err := c.do(req)
	if err != nil {
		return nil, fmt.Errorf("oidc: could not reach token endpoint: %w", err)
	}
	if status < 200 || status > 299 {
		var refused struct {
			Error       string `json:"error"`
			Description string `json:"error_description"`
		}
		if json.Unmarshal(body, &refused) == nil && refused.Error != "" {
			if refused.Description != "" {
				return nil, fmt.Errorf("oidc: token exchange failed (%s: %s)", refused.Error, refused.Description)
			}

			return nil, fmt.Errorf("oidc: token exchange failed (%s)", refused.Error)
		}

		return nil, fmt.Errorf("oidc: token exchange failed with HTTP %d", status)
	}

	var tokenRes struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &tokenRes); err != nil || tokenRes.AccessToken == "" {
		return nil, errors.New("oidc: token response did not include an access token")
	}

	return c.fetchUserInfo(ctx, ep.UserInfoURL, tokenRes.AccessToken)
}

func (c *Client) fetchUserInfo(ctx context.Context, userInfoURL, accessToken string) (*Profile, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, userInfoURL, nil)
	if err != nil {
		return nil, fmt.Errorf("oidc: invalid userinfo endpoint: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")

	status, body, err := c.do(req)
	if err != nil {
		return nil, fmt.Errorf("oidc: could not reach userinfo endpoint: %w", err)
	}
	if status < 200 || status > 299 {
		return nil, fmt.Errorf("oidc: userinfo request failed with HTTP %d", status)
	}

	var claims map[string]any
	if err := json.Unmarshal(body, &claims); err != nil {
		return nil, fmt.Errorf("oidc: invalid userinfo JSON: %w", err)
	}

	sub := claimString(claims, "sub")
	if sub == "" {
		return nil, errors.New("oidc: userinfo response had no sub claim")
	}

	email := strings.ToLower(strings.TrimSpace(claimString(claims, "email")))
	verified := false
	switch v := claims["email_verified"].(type) {
	case bool:
		verified = v
	case string:
		verified = strings.EqualFold(v, "true")
	}

	name := strings.TrimSpace(claimString(claims, "name"))
	nickname := strings.TrimSpace(claimString(claims, "preferred_username"))
	if name == "" {
		given := strings.TrimSpace(claimString(claims, "given_name"))
		family := strings.TrimSpace(claimString(claims, "family_name"))
		name = strings.TrimSpace(given + " " + family)
	}

	return &Profile{
		ID:            sub,
		Name:          name,
		Nickname:      nickname,
		Email:         email,
		EmailVerified: verified && email != "",
	}, nil
}

func (c *Client) resolveEndpoints(ctx context.Context) (endpoints, error) {
	if c.cfg.AuthorizeURL != "" && c.cfg.TokenURL != "" && c.cfg.UserInfoURL != "" {
		return endpoints{
			AuthorizeURL: c.cfg.AuthorizeURL,
			TokenURL:     c.cfg.TokenURL,
			UserInfoURL:  c.cfg.UserInfoURL,
		}, nil
	}

	c.mu.Lock()
	if c.cached.AuthorizeURL != "" && time.Now().Before(c.cachedExpiry) {
		ep := c.cached
		c.mu.Unlock()
		return ep, nil
	}
	c.mu.Unlock()

	discoveryURL := c.cfg.IssuerURL + "/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, discoveryURL, nil)
	if err != nil {
		return endpoints{}, fmt.Errorf("oidc: invalid discovery URL: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	status, body, err := c.do(req)
	if err != nil {
		return endpoints{}, fmt.Errorf("oidc: could not fetch discovery document: %w", err)
	}
	if status < 200 || status > 299 {
		return endpoints{}, fmt.Errorf("oidc: discovery document returned HTTP %d", status)
	}

	var discovered endpoints
	if err := json.Unmarshal(body, &discovered); err != nil {
		return endpoints{}, fmt.Errorf("oidc: invalid discovery JSON: %w", err)
	}

	ep := endpoints{
		AuthorizeURL: firstNonEmpty(c.cfg.AuthorizeURL, discovered.AuthorizeURL),
		TokenURL:     firstNonEmpty(c.cfg.TokenURL, discovered.TokenURL),
		UserInfoURL:  firstNonEmpty(c.cfg.UserInfoURL, discovered.UserInfoURL),
	}
	if ep.AuthorizeURL == "" || ep.TokenURL == "" || ep.UserInfoURL == "" {
		return endpoints{}, errors.New("oidc: discovery document is missing required endpoints")
	}

	c.mu.Lock()
	c.cached = ep
	c.cachedExpiry = time.Now().Add(discoveryTTL)
	c.mu.Unlock()

	return ep, nil
}

func (c *Client) do(req *http.Request) (int, []byte, error) {
	res, err := c.httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = res.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(res.Body, maxResponseBytes))

	return res.StatusCode, body, err
}

func claimString(claims map[string]any, key string) string {
	v, _ := claims[key].(string)
	return v
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func randomToken(bytes int) (string, error) {
	buf := make([]byte, bytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}

	return base64.RawURLEncoding.EncodeToString(buf), nil
}
