package services

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/session"

	"app/internal/engine"
	"app/internal/oidc"
	"app/internal/realtime"
	"app/internal/storage"
	"app/internal/uploads"
)

type syncReconcileState struct {
	mu            sync.Mutex
	dirtyGen      atomic.Uint64
	reconciledGen atomic.Uint64
}

// SessionReader holds the read-only session store and optional payload decrypter
// matching middleware.StartSession's read path.
type SessionReader struct {
	Store     session.Store
	Encrypter *crypt.Encrypter
	Encrypt   bool
}

// Services holds application-wide dependencies shared across requests.
type Services struct {
	Box          *storage.Box
	Uploads      *uploads.Store
	Engine       *engine.Syncthing
	OIDC         *oidc.Client
	PublicShares bool
	AppURL       string
	// SyncConfigured is true when this server runs or talks to Syncthing.
	SyncConfigured bool
	// DatabaseBackups is true when Skrin makes a backup of its database every day.
	DatabaseBackups bool
	// UpdateChecks is true when Skrin asks GitHub for a newer release every day.
	UpdateChecks bool
	// MacReleases is the address that publishes the Mac app, or empty.
	MacReleases string
	// AgentEventKeepAlive overrides the SSE keep-alive interval for /api/agent/events when positive.
	AgentEventKeepAlive time.Duration
	// Realtime is the shared in-process event hub backing browser WebSockets and skrin-agent SSE push.
	Realtime *realtime.Hub
	// WSPingInterval overrides the WebSocket heartbeat ping interval when positive.
	WSPingInterval time.Duration
	// WSPongTimeout overrides the WebSocket heartbeat pong timeout when positive.
	WSPongTimeout time.Duration

	sync          *syncReconcileState
	engineWatcher *engineWatcherState
	webEcho       *webEchoTracker
	sessionMu     sync.RWMutex
	sessionReader SessionReader
}

func New(env *config.Env, _ *laravel.App) Services {
	dir := env.String("SKRIN_DATA_DIR", "data")
	stateDir := env.String("SKRIN_STATE_DIR", "")
	box, err := storage.NewWithState(dir, stateDir)
	if err != nil {
		panic(err)
	}

	st := engine.NewSyncthing(engine.SyncthingConfig{
		BaseURL:   env.String("SKRIN_SYNCTHING_URL", "http://127.0.0.1:8384"),
		APIKey:    env.String("SKRIN_SYNCTHING_API_KEY", ""),
		Binary:    env.String("SKRIN_SYNCTHING_BIN", ""),
		HomeDir:   filepath.Join(box.StateRoot(), ".skrin-syncthing"),
		Addresses: env.String("SKRIN_SYNCTHING_ADDRESSES", ""),
		Options: engine.NetworkOptions{
			GlobalDiscovery: env.Bool("SKRIN_SYNCTHING_GLOBAL_DISCOVERY", false),
			Relays:          env.Bool("SKRIN_SYNCTHING_RELAYS", false),
			NAT:             env.Bool("SKRIN_SYNCTHING_NAT", false),
		},
	})

	var scopes []string
	for _, s := range strings.FieldsFunc(env.String("OIDC_SCOPES", ""), func(r rune) bool {
		return r == ' ' || r == ','
	}) {
		if s != "" {
			scopes = append(scopes, s)
		}
	}

	oidcClient := oidc.New(oidc.Config{
		ProviderName: env.String("OIDC_PROVIDER_NAME", "Single sign-on"),
		IssuerURL:    env.String("OIDC_ISSUER_URL", ""),
		ClientID:     env.String("OIDC_CLIENT_ID", ""),
		ClientSecret: env.String("OIDC_CLIENT_SECRET", ""),
		RedirectURI:  env.String("OIDC_REDIRECT_URI", ""),
		AuthorizeURL: env.String("OIDC_AUTHORIZE_URL", ""),
		TokenURL:     env.String("OIDC_TOKEN_URL", ""),
		UserInfoURL:  env.String("OIDC_USERINFO_URL", ""),
		Scopes:       scopes,
		AllowSignup:  env.Bool("OIDC_ALLOW_SIGNUP", true),
	})

	uploadStore := uploads.NewStore(box)
	if raw := env.String("SKRIN_MAX_UPLOAD_SIZE", ""); raw != "" {
		uploadStore.SetMaxUploadSize(uploads.ParseMaxUploadSize(raw))
	}
	if raw := env.String("SKRIN_MIN_FREE_SPACE", ""); raw != "" {
		uploadStore.SetMinFreeSpace(uploads.ParseMinFreeSpace(raw))
	}

	return Services{
		Box:             box,
		Uploads:         uploadStore,
		Engine:          st,
		OIDC:            oidcClient,
		PublicShares:    env.Bool("SKRIN_PUBLIC_SHARES", false),
		AppURL:          env.String("APP_URL", ""),
		SyncConfigured:  env.String("SKRIN_SYNCTHING_BIN", "") != "" || env.String("SKRIN_SYNCTHING_API_KEY", "") != "",
		DatabaseBackups: env.Bool("SKRIN_DATABASE_BACKUPS", true),
		UpdateChecks:    env.Bool("SKRIN_UPDATE_CHECKS", true),
		MacReleases:     strings.TrimRight(env.String("SKRIN_MAC_RELEASES", ""), "/"),
		Realtime:        realtime.NewHub(realtime.Options{}),
		sync:            &syncReconcileState{},
		engineWatcher:   &engineWatcherState{},
		webEcho:         newWebEchoTracker(),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}

// SetSessionReader records the active session store and optional decrypter for
// read-only session checks on WebSockets.
func (s *Services) SetSessionReader(reader SessionReader) {
	if s == nil || reader.Store == nil {
		return
	}
	s.sessionMu.Lock()
	s.sessionReader = reader
	s.sessionMu.Unlock()
}

// SessionReader returns the active read-only session reader configuration.
func (s *Services) SessionReader() SessionReader {
	if s == nil {
		return SessionReader{}
	}
	s.sessionMu.RLock()
	defer s.sessionMu.RUnlock()
	return s.sessionReader
}

// MarkSyncDirty records that a sync-engine mutation was skipped or failed and must be reconciled once Syncthing is up.
func (s *Services) MarkSyncDirty() {
	if s == nil || s.sync == nil {
		return
	}
	s.sync.dirtyGen.Add(1)
}

// SyncDirty reports whether a missed sync-engine change is waiting for reconciliation.
func (s *Services) SyncDirty() bool {
	if s == nil || s.sync == nil {
		return false
	}
	return s.sync.reconciledGen.Load() < s.sync.dirtyGen.Load()
}

// ReconcileIfDirty runs fn under a mutex when MarkSyncDirty has been called since the last successful reconcile.
func (s *Services) ReconcileIfDirty(ctx context.Context, fn func(context.Context) error) error {
	if s == nil || s.sync == nil || !s.SyncDirty() {
		return nil
	}
	s.sync.mu.Lock()
	defer s.sync.mu.Unlock()

	gen := s.sync.dirtyGen.Load()
	if s.sync.reconciledGen.Load() >= gen {
		return nil
	}
	if err := fn(ctx); err != nil {
		return err
	}
	s.sync.reconciledGen.Store(gen)

	return nil
}
