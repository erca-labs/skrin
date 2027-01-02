// Package realtime serves authenticated (/ws) and shared WebSocket transport helpers.
package realtime

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"go.laravel.com/model"
	"go.laravel.com/session"
	"go.laravel.com/web"

	rt "app/internal/realtime"
	"app/models"
	"app/services"
)

const (
	defaultPingInterval = 25 * time.Second
	defaultPongTimeout  = 10 * time.Second
	writeTimeout        = 5 * time.Second
	maxReadBytes        = 4096
)

// ValidateOrigin enforces strict same-origin checks for WebSocket upgrades.
func ValidateOrigin(r *web.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return false
	}

	u, err := url.Parse(origin)
	if err != nil || u.User != nil || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	if u.Path != "" && u.Path != "/" {
		return false
	}

	originScheme := strings.ToLower(u.Scheme)
	if originScheme != "http" && originScheme != "https" {
		return false
	}
	reqScheme := "http"
	if r.IsSecure() {
		reqScheme = "https"
	}
	if reqScheme == "https" && originScheme != "https" {
		return false
	}

	originHost := normalizeHostPort(u.Host, originScheme)
	reqHost := normalizeHostPort(r.Host, reqScheme)
	if originHost == "" || reqHost == "" {
		return false
	}

	return strings.EqualFold(originHost, reqHost)
}

func normalizeHostPort(hostport, scheme string) string {
	hostport = strings.TrimSpace(hostport)
	if hostport == "" {
		return ""
	}
	defaultPort := "80"
	if scheme == "https" {
		defaultPort = "443"
	}

	if host, port, err := net.SplitHostPort(hostport); err == nil {
		if port == defaultPort {
			return strings.ToLower(host)
		}
		return strings.ToLower(net.JoinHostPort(host, port))
	}
	// Bare IPv6 literal wrapped in brackets without port
	if strings.HasPrefix(hostport, "[") && strings.HasSuffix(hostport, "]") {
		return strings.ToLower(hostport[1 : len(hostport)-1])
	}
	return strings.ToLower(hostport)
}

// ParseCursor reads optional reconnect query parameters (?since=<seq>&server=<id>).
func ParseCursor(r *web.Request) (uint64, string) {
	q := r.URL.Query()
	var since uint64
	if raw := strings.TrimSpace(q.Get("since")); raw != "" {
		if parsed, err := strconv.ParseUint(raw, 10, 64); err == nil {
			since = parsed
		}
	}
	serverID := strings.TrimSpace(q.Get("server"))
	if len(serverID) > 64 {
		serverID = serverID[:64]
	}
	return since, serverID
}

// Connect upgrades an authenticated browser session to a live WebSocket at GET /ws.
func Connect(r *web.Request) *web.Response {
	if !ValidateOrigin(r) {
		return web.Abort(http.StatusForbidden)
	}

	current := models.CurrentUser(r)
	if current == nil || current.IsBlocked() {
		return web.Abort(http.StatusUnauthorized)
	}

	userID := current.ID
	userAuthID := current.AuthIdentifier()
	sessionID := r.Session().ID()
	since, serverID := ParseCursor(r)
	svc := services.From(r)
	appCtx := r.Context()

	return web.WrapHandler(http.HandlerFunc(func(w http.ResponseWriter, hr *http.Request) {
		conn, err := websocket.Accept(w, hr, &websocket.AcceptOptions{
			InsecureSkipVerify: true, // Origin strictly validated above.
		})
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()
		conn.SetReadLimit(maxReadBytes)

		sub, hello, replay := svc.Realtime.SubscribeUser(userID, sessionID, since, serverID)
		defer sub.Close()

		// Revalidate account and session after subscribing so a block/removal,
		// logout, or remote session revocation racing the handshake never leaves
		// a revoked socket open.
		freshUser, err := model.Query[models.User]().Find(appCtx, userID)
		if err != nil || freshUser.IsBlocked() {
			reason := rt.ReasonAccountBlocked
			if err != nil || freshUser.IsRemoved() {
				reason = rt.ReasonAccountRemoved
			}
			SendRevokedAndClose(hr.Context(), conn, rt.RevokedPayload{
				Scope:  rt.ScopeAccount,
				Reason: reason,
			})
			return
		}
		if !isSessionActive(appCtx, svc, sub, userAuthID) {
			SendRevokedAndClose(hr.Context(), conn, rt.RevokedPayload{
				Scope:  rt.ScopeSession,
				Reason: rt.ReasonSessionRevoked,
			})
			return
		}

		ServeLoop(hr.Context(), conn, LoopConfig{
			Hello:        hello,
			Replay:       replay,
			Messages:     sub.Messages,
			Resync:       sub.Resync,
			Revoked:      sub.Revoked,
			Closed:       sub.Closed,
			PingInterval: svc.WSPingInterval,
			PongTimeout:  svc.WSPongTimeout,
			CheckSession: func(ctx context.Context) bool {
				return isSessionActive(ctx, svc, sub, userAuthID)
			},
		})
	}))(r)
}

// isSessionActive performs a read-only check against the session store to verify
// that the subscriber's session still exists, has not expired, and belongs to userAuthID,
// decrypting the payload when SESSION_ENCRYPT is enabled and honoring the brief rebind
// grace window while a regenerated session ID is being persisted.
func isSessionActive(ctx context.Context, svc *services.Services, sub *rt.UserSubscription, userAuthID string) bool {
	reader := svc.SessionReader()
	sessionID := sub.SessionID()
	if reader.Store == nil || sessionID == "" {
		return true
	}
	raw, err := reader.Store.Read(ctx, sessionID)
	if err != nil {
		// Transient store error: fail open for this tick rather than kicking everyone out.
		return true
	}
	if raw == nil {
		return sub.IsRebindGraceActive != nil && sub.IsRebindGraceActive()
	}
	if sub.MarkSessionPersisted != nil {
		sub.MarkSessionPersisted()
	}
	if reader.Encrypt {
		if reader.Encrypter == nil {
			return false
		}
		decrypted, err := reader.Encrypter.DecryptString(string(raw))
		if err != nil {
			raw = nil
		} else {
			raw = []byte(decrypted)
		}
	}
	s := session.New(sessionID, raw)
	uid, ok := s.Value[string](session.UserIDKey)
	return ok && uid == userAuthID
}

// LoopConfig configures a WebSocket read/write/heartbeat session loop.
type LoopConfig struct {
	Hello        rt.HelloInfo
	Replay       []rt.Message
	Messages     <-chan rt.Message
	Resync       <-chan struct{}
	Revoked      <-chan rt.RevokedPayload
	Closed       <-chan struct{}
	ExpiresAt    *time.Time
	PingInterval time.Duration
	PongTimeout  time.Duration
	CheckSession func(context.Context) bool
}

type clientFrame struct {
	Type string `json:"type"`
}

// ServeLoop runs the WebSocket session loop until client disconnect, revocation, expiry,
// heartbeat timeout, or server shutdown, leaving zero leaked goroutines on return.
func ServeLoop(parentCtx context.Context, conn *websocket.Conn, cfg LoopConfig) {
	ctx, cancel := context.WithCancel(parentCtx)
	defer cancel()

	// Abort before writing hello or any buffered replay frames if already revoked/closed.
	select {
	case payload := <-cfg.Revoked:
		SendRevokedAndClose(ctx, conn, payload)
		return
	case <-cfg.Closed:
		select {
		case payload := <-cfg.Revoked:
			SendRevokedAndClose(ctx, conn, payload)
		default:
			_ = conn.Close(websocket.StatusGoingAway, "server shutting down")
		}
		return
	default:
	}

	// Send initial hello and any buffered replay events.
	if err := writeMessage(ctx, conn, rt.Message{
		Type:     rt.TypeHello,
		Seq:      cfg.Hello.Seq,
		ServerID: cfg.Hello.ServerID,
		Payload:  rt.HelloPayload{Resync: cfg.Hello.Resync},
	}); err != nil {
		return
	}
	for _, msg := range cfg.Replay {
		select {
		case payload := <-cfg.Revoked:
			SendRevokedAndClose(ctx, conn, payload)
			return
		case <-cfg.Closed:
			select {
			case payload := <-cfg.Revoked:
				SendRevokedAndClose(ctx, conn, payload)
			default:
				_ = conn.Close(websocket.StatusGoingAway, "server shutting down")
			}
			return
		default:
		}
		if err := writeMessage(ctx, conn, msg); err != nil {
			return
		}
	}

	pongCh := make(chan struct{}, 1)
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		for {
			msgType, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			if msgType == websocket.MessageText {
				var frame clientFrame
				if json.Unmarshal(data, &frame) == nil && frame.Type == "ping" {
					select {
					case pongCh <- struct{}{}:
					default:
					}
				}
			}
		}
	}()
	defer func() {
		cancel()
		_ = conn.CloseNow()
		<-readDone
	}()

	pingInterval := cfg.PingInterval
	if pingInterval <= 0 {
		pingInterval = defaultPingInterval
	}
	pongTimeout := cfg.PongTimeout
	if pongTimeout <= 0 {
		pongTimeout = defaultPongTimeout
	}

	pingTicker := time.NewTicker(pingInterval)
	defer pingTicker.Stop()

	var expiryTimer *time.Timer
	var expiryC <-chan time.Time
	if cfg.ExpiresAt != nil {
		d := time.Until(*cfg.ExpiresAt)
		if d <= 0 {
			SendRevokedAndClose(ctx, conn, rt.RevokedPayload{
				Scope:  rt.ScopeShare,
				Reason: rt.ReasonShareExpired,
			})
			return
		}
		expiryTimer = time.NewTimer(d)
		defer expiryTimer.Stop()
		expiryC = expiryTimer.C
	}

	for {
		// Prioritize revocation and overflow resync signals before normal messages.
		select {
		case payload := <-cfg.Revoked:
			SendRevokedAndClose(ctx, conn, payload)
			return
		case <-cfg.Resync:
			if err := writeMessage(ctx, conn, rt.Message{
				Type:     rt.TypeResync,
				ServerID: cfg.Hello.ServerID,
				Payload:  rt.ResyncPayload{Reason: "overflow"},
			}); err != nil {
				return
			}
			continue
		default:
		}

		select {
		case <-ctx.Done():
			_ = conn.Close(websocket.StatusGoingAway, "closing")
			return
		case <-readDone:
			return
		case payload := <-cfg.Revoked:
			SendRevokedAndClose(ctx, conn, payload)
			return
		case <-cfg.Closed:
			// Check whether a revocation payload arrived just before Closed.
			select {
			case payload := <-cfg.Revoked:
				SendRevokedAndClose(ctx, conn, payload)
			default:
				_ = conn.Close(websocket.StatusGoingAway, "server shutting down")
			}
			return
		case <-expiryC:
			SendRevokedAndClose(ctx, conn, rt.RevokedPayload{
				Scope:  rt.ScopeShare,
				Reason: rt.ReasonShareExpired,
			})
			return
		case <-cfg.Resync:
			if err := writeMessage(ctx, conn, rt.Message{
				Type:     rt.TypeResync,
				ServerID: cfg.Hello.ServerID,
				Payload:  rt.ResyncPayload{Reason: "overflow"},
			}); err != nil {
				return
			}
		case msg := <-cfg.Messages:
			if err := writeMessage(ctx, conn, msg); err != nil {
				return
			}
		case <-pongCh:
			if err := writeMessage(ctx, conn, rt.Message{Type: "pong"}); err != nil {
				return
			}
		case <-pingTicker.C:
			if cfg.CheckSession != nil && !cfg.CheckSession(ctx) {
				SendRevokedAndClose(ctx, conn, rt.RevokedPayload{
					Scope:  rt.ScopeSession,
					Reason: rt.ReasonSessionRevoked,
				})
				return
			}
			pingCtx, pingCancel := context.WithTimeout(ctx, pongTimeout)
			err := conn.Ping(pingCtx)
			pingCancel()
			if err != nil {
				_ = conn.Close(websocket.StatusPolicyViolation, "heartbeat timeout")
				return
			}
		}
	}
}

func writeMessage(parent context.Context, conn *websocket.Conn, msg rt.Message) error {
	ctx, cancel := context.WithTimeout(parent, writeTimeout)
	defer cancel()
	return wsjson.Write(ctx, conn, msg)
}

// SendRevokedAndClose sends a typed revoked frame and closes the WebSocket connection cleanly.
func SendRevokedAndClose(parent context.Context, conn *websocket.Conn, payload rt.RevokedPayload) {
	_ = writeMessage(parent, conn, rt.Message{
		Type:    rt.TypeRevoked,
		Payload: payload,
	})
	_ = conn.Close(websocket.StatusNormalClosure, "revoked")
}
