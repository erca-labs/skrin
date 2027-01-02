package bootstrap

import (
	"context"
	"net/http"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/middleware"
	"go.laravel.com/session"
	"go.laravel.com/web"

	"app/services"
)

// startSession starts the session like the framework's middleware, except that
// background requests only read it. A request saves the whole session as it
// was when the request began, so a prefetch or a slow deferred prop could
// otherwise undo what a request in the meantime stored, such as a new invite
// link that's shown once.
type startSession struct {
	middleware.StartSession
}

func (m startSession) Handle(r *web.Request, next web.Next) *web.Response {
	start := m.StartSession
	if start.Store != nil {
		cfg := config.From(r).Session
		var enc *crypt.Encrypter
		if cfg.Encrypt {
			if e, err := crypt.From(r); err == nil {
				enc = e
			}
		}
		services.From(r).SetSessionReader(services.SessionReader{
			Store:     start.Store,
			Encrypter: enc,
			Encrypt:   cfg.Encrypt,
		})
		if isBackground(r) {
			start.Store = readOnlyStore{start.Store}
		}
	}

	return start.Handle(r, next)
}

// isBackground reports whether the page sends this on its own: a prefetch, a
// partial reload such as the one for deferred props, or a WebSocket upgrade.
func isBackground(r *web.Request) bool {
	return r.Method == http.MethodGet &&
		(r.IsPrefetch() || r.Header.Get("X-Inertia-Partial-Component") != "" || strings.EqualFold(r.Header.Get("Upgrade"), "websocket"))
}

type readOnlyStore struct {
	session.Store
}

// Write saves only new sessions, which no other request can have changed.
func (s readOnlyStore) Write(ctx context.Context, id string, payload []byte, write session.Write) error {
	if write.Existing {
		return nil
	}

	return s.Store.Write(ctx, id, payload, write)
}

func readOnlyInBackground(stack web.Stack) {
	for i, mw := range stack {
		if start, ok := mw.(middleware.StartSession); ok {
			stack[i] = startSession{start}
		}
	}
}
