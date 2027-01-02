package publicshares

import (
	"context"
	"net/http"

	"github.com/coder/websocket"
	"go.laravel.com/date"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/accounts"
	realtimehandler "app/handlers/realtime"
	rt "app/internal/realtime"
	"app/models"
	"app/services"
)

// WebSocket upgrades a public share page (/s/{slug}) to a share-scoped WebSocket at GET /s/{slug}/ws.
// It enforces strict Origin validation, password unlock cookies, and share validity, and never exposes
// internal folder IDs or paths outside the shared subtree.
func WebSocket(r *web.Request) *web.Response {
	if !realtimehandler.ValidateOrigin(r) {
		return web.Abort(http.StatusForbidden)
	}

	share, _, ok, errRes := loadShare(r)
	if !ok {
		return errRes
	}
	if share.HasPassword() && !isUnlocked(r, share.Slug) {
		return web.Abort(http.StatusForbidden)
	}

	since, serverID := realtimehandler.ParseCursor(r)
	svc := services.From(r)
	appCtx := r.Context()
	shareID := share.ID
	initialPWHash := ""
	if share.PasswordHash != nil {
		initialPWHash = *share.PasswordHash
	}
	expiresAt := share.ExpiresAt

	return web.WrapHandler(http.HandlerFunc(func(w http.ResponseWriter, hr *http.Request) {
		conn, err := websocket.Accept(w, hr, &websocket.AcceptOptions{
			InsecureSkipVerify: true, // Origin strictly validated above.
		})
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()
		conn.SetReadLimit(4096)

		sub, hello, replay := svc.Realtime.SubscribeShare(shareID, since, serverID)
		defer sub.Close()

		// Revalidate share state after subscribing so a concurrent deletion, expiry,
		// password change, or maker block/access revocation never leaves a stale socket open.
		if reason := revalidateShare(appCtx, shareID, initialPWHash); reason != "" {
			realtimehandler.SendRevokedAndClose(hr.Context(), conn, rt.RevokedPayload{
				Scope:  rt.ScopeShare,
				Reason: reason,
			})
			return
		}

		realtimehandler.ServeLoop(hr.Context(), conn, realtimehandler.LoopConfig{
			Hello:        hello,
			Replay:       replay,
			Messages:     sub.Messages,
			Resync:       sub.Resync,
			Revoked:      sub.Revoked,
			Closed:       sub.Closed,
			ExpiresAt:    expiresAt,
			PingInterval: svc.WSPingInterval,
			PongTimeout:  svc.WSPongTimeout,
		})
	}))(r)
}

func revalidateShare(ctx context.Context, shareID int64, initialPWHash string) string {
	fresh, err := model.Query[models.Share]().Find(ctx, shareID)
	if err != nil {
		return rt.ReasonShareDeleted
	}
	if fresh.IsExpired(date.Now(ctx)) {
		return rt.ReasonShareExpired
	}
	curPWHash := ""
	if fresh.PasswordHash != nil {
		curPWHash = *fresh.PasswordHash
	}
	if curPWHash != initialPWHash {
		return rt.ReasonSharePasswordChanged
	}
	maker, err := model.Query[models.User]().Find(ctx, fresh.CreatedBy)
	if err != nil || maker.BlockedAt != nil {
		return rt.ReasonShareUnavailable
	}
	access, err := accounts.FindAccessibleFolder(ctx, &maker, fresh.FolderID)
	if err != nil || (fresh.Mode == models.ShareModeDrop && !access.CanEdit()) {
		return rt.ReasonShareUnavailable
	}
	return ""
}
