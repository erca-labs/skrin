package oidc_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"app/internal/oidc"
)

func TestDiscoveryPKCEAndExchange(t *testing.T) {
	var gotVerifier string
	var gotCode string
	var gotClientID string
	var gotSecret string
	var gotRedirectURI string
	discoveryCalls := 0

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			discoveryCalls++
			_ = json.NewEncoder(w).Encode(map[string]string{
				"authorization_endpoint": srv.URL + "/authorize",
				"token_endpoint":         srv.URL + "/api/oidc/token",
				"userinfo_endpoint":      srv.URL + "/api/oidc/userinfo",
			})
		case "/api/oidc/token":
			if err := r.ParseForm(); err != nil {
				t.Errorf("parse form: %v", err)
			}
			gotVerifier = r.FormValue("code_verifier")
			gotCode = r.FormValue("code")
			gotClientID = r.FormValue("client_id")
			gotSecret = r.FormValue("client_secret")
			gotRedirectURI = r.FormValue("redirect_uri")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "tok-123",
				"token_type":   "Bearer",
			})
		case "/api/oidc/userinfo":
			if r.Header.Get("Authorization") != "Bearer tok-123" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sub":                "oidc-user-1",
				"name":               "Pat",
				"preferred_username": "pat",
				"email":              "Pat@Example.com",
				"email_verified":     true,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := oidc.New(oidc.Config{
		ProviderName: "Pocket ID",
		IssuerURL:    srv.URL,
		ClientID:     "skrin-client",
		ClientSecret: "skrin-secret",
		AllowSignup:  true,
	})

	pending, authURL, err := client.Start(t.Context(), "https://skrin.local/auth/oidc/callback", "inv-1")
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	parsed, err := url.Parse(authURL)
	if err != nil {
		t.Fatalf("parse authURL: %v", err)
	}
	q := parsed.Query()
	if q.Get("client_id") != "skrin-client" || q.Get("state") != pending.State {
		t.Fatalf("unexpected auth params: %v", q)
	}
	sum := sha256.Sum256([]byte(pending.Verifier))
	wantChallenge := base64.RawURLEncoding.EncodeToString(sum[:])
	if q.Get("code_challenge") != wantChallenge || q.Get("code_challenge_method") != "S256" {
		t.Fatalf("PKCE challenge mismatch: got %q (%q)", q.Get("code_challenge"), q.Get("code_challenge_method"))
	}

	profile, err := client.Exchange(t.Context(), pending, "code-xyz")
	if err != nil {
		t.Fatalf("Exchange failed: %v", err)
	}
	if discoveryCalls != 1 {
		t.Fatalf("expected discovery to be cached (1 call), got %d", discoveryCalls)
	}
	if gotCode != "code-xyz" || gotVerifier != pending.Verifier || gotClientID != "skrin-client" || gotSecret != "skrin-secret" || gotRedirectURI != "https://skrin.local/auth/oidc/callback" {
		t.Fatalf("unexpected token request values")
	}
	if profile.ID != "oidc-user-1" || profile.Name != "Pat" || profile.Nickname != "pat" || profile.VerifiedEmail() != "pat@example.com" {
		t.Fatalf("unexpected profile: %+v", profile)
	}
}

func TestUnverifiedEmailIsNotReturnedByVerifiedEmail(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok"})
		case "/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sub":            "u-2",
				"email":          "alex@example.com",
				"email_verified": false,
			})
		}
	}))
	defer srv.Close()

	client := oidc.New(oidc.Config{
		ClientID:     "cid",
		AuthorizeURL: srv.URL + "/authorize",
		TokenURL:     srv.URL + "/token",
		UserInfoURL:  srv.URL + "/userinfo",
	})
	pending, _, err := client.Start(t.Context(), "https://skrin.local/auth/oidc/callback", "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	profile, err := client.Exchange(t.Context(), pending, "c")
	if err != nil {
		t.Fatalf("Exchange: %v", err)
	}
	if profile.Email != "alex@example.com" || profile.EmailVerified || profile.VerifiedEmail() != "" {
		t.Fatalf("expected unverified email, got %+v", profile)
	}
}
