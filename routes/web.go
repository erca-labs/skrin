package routes

import (
	"net/http"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/accounts"
	"app/handlers/account"
	"app/handlers/agentdist"
	"app/handlers/conflicts"
	"app/handlers/design"
	"app/handlers/devices"
	"app/handlers/files"
	"app/handlers/folders"
	"app/handlers/history"
	"app/handlers/home"
	"app/handlers/invites"
	"app/handlers/oauth"
	"app/handlers/passkeys"
	"app/handlers/people"
	"app/handlers/publicshares"
	"app/handlers/realtime"
	"app/handlers/resets"
	"app/handlers/sessions"
	"app/handlers/settings"
	"app/handlers/setup"
	"app/handlers/shares"
	"app/handlers/status"
	"app/handlers/trash"
	"app/handlers/uploads"
	"app/health"
	uploadstore "app/internal/uploads"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/setup", setup.Create).Name("setup")
	route.Post("/setup", setup.Store)

	route.Get("/install", agentdist.Install)
	route.Get("/install-mac", agentdist.InstallMac)
	route.Get("/downloads/agent/{os}/{arch}", agentdist.Download)

	route.Get("/invites/{token}", invites.Show).Name("invites.show")
	route.Post("/invites/{token}", invites.Store)

	// tus PATCH bodies use application/offset+octet-stream, which hits the
	// framework's 2 MiB Limits.Body default instead of Limits.Uploads. Allow
	// MaxChunkSize + 1 so Store.Append can reject oversized chunks with a tus 413.
	tusPatchLimits := web.Limits{Body: uploadstore.MaxChunkSize + 1}

	route.Get("/s/{slug}", publicshares.Show).Name("shares.public")
	route.Get("/s/{slug}/ws", publicshares.WebSocket).Timeout(0)
	route.Post("/s/{slug}/unlock", publicshares.Unlock)
	route.Get("/s/{slug}/download", publicshares.Download)
	route.Get("/s/{slug}/preview", publicshares.Preview)
	route.Options("/s/{slug}/uploads", publicshares.DropOptions)
	route.Post("/s/{slug}/uploads", publicshares.DropCreate)
	route.Match([]string{http.MethodHead}, "/s/{slug}/uploads/{upload}", publicshares.DropHead)
	route.Patch("/s/{slug}/uploads/{upload}", publicshares.DropPatch).Limits(tusPatchLimits)
	route.Delete("/s/{slug}/uploads/{upload}", publicshares.DropDestroy)

	route.Get("/reset/{token}", resets.Show).Name("reset.show")
	route.Post("/reset/{token}", resets.Store)

	route.Middleware(auth.RedirectIfAuthenticated{}).Group(func(route *routing.Router) {
		route.Get("/auth/oidc/redirect", oauth.Redirect).Name("oidc.redirect")
	})
	// A signed-in user comes back here after confirming who they are.
	route.Get("/auth/oidc/callback", oauth.Callback).Name("oidc.callback")

	route.Middleware(accounts.RequireSetup{}, auth.RedirectIfAuthenticated{}).Group(func(route *routing.Router) {
		route.Get("/login", sessions.Create).Name("login")
		route.Post("/login", sessions.Store)
	})

	route.Middleware(accounts.RequireSetup{}, auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Get("/", home.Index).Name("home")
		route.Get("/ws", realtime.Connect).Timeout(0)
		route.Delete("/session", sessions.Destroy)

		route.Post("/folders", folders.Store)
		route.Get("/folders/{folder}", files.Show).Name("folders.show")
		route.Delete("/folders/{folder}", folders.Destroy)
		route.Get("/folders/{folder}/search", files.Search)
		route.Get("/folders/{folder}/thumb", files.Thumb)
		route.Get("/folders/{folder}/download", files.Download)
		route.Post("/folders/{folder}/download", files.DownloadSelected)
		route.Get("/folders/{folder}/preview", files.Preview)
		route.Get("/folders/{folder}/directories", files.Directories)
		route.Post("/folders/{folder}/directories", files.MakeDir)
		route.Put("/folders/{folder}/rename", files.Rename)
		route.Put("/folders/{folder}/move", files.Move)
		route.Post("/folders/{folder}/trash", files.Trash)
		route.Options("/folders/{folder}/uploads", uploads.Options)
		route.Post("/folders/{folder}/uploads", uploads.Create)
		route.Match([]string{http.MethodHead}, "/folders/{folder}/uploads/{upload}", uploads.Head)
		route.Patch("/folders/{folder}/uploads/{upload}", uploads.Patch).Limits(tusPatchLimits)
		route.Delete("/folders/{folder}/uploads/{upload}", uploads.Destroy)
		route.Post("/folders/{folder}/members", folders.StoreMember)
		route.Delete("/folders/{folder}/members/{user}", folders.DestroyMember)
		route.Post("/folders/{folder}/invites", folders.StoreInvite)
		route.Delete("/folders/{folder}/invites/{invite}", folders.DestroyInvite)
		route.Post("/folders/{folder}/shares", shares.Store)

		route.Get("/shares", shares.Index).Name("shares")
		route.Delete("/shares/{share}", shares.Destroy)

		route.Get("/trash", trash.Index).Name("trash")
		route.Post("/trash/{item}/restore", trash.Restore)
		route.Delete("/trash/{item}", trash.Destroy)
		route.Post("/trash/folders/{folder}/restore", trash.RestoreFolder)
		route.Delete("/trash/folders/{folder}", trash.DestroyFolder)
		route.Post("/trash/synced/{folder}/restore", trash.RestoreSynced)
		route.Delete("/trash/synced/{folder}", trash.DestroySynced)

		route.Get("/history", history.Index).Name("history")
		route.Post("/folders/{folder}/history/restore", history.Restore)
		route.Get("/folders/{folder}/versions", history.Versions)
		route.Post("/folders/{folder}/versions/restore", history.RestoreVersion)

		route.Get("/conflicts", conflicts.Index).Name("conflicts")
		route.Post("/folders/{folder}/conflicts/resolve", conflicts.Resolve)

		route.Get("/devices", devices.Index).Name("devices")
		route.Post("/devices/pairings", devices.StorePairing)
		route.Delete("/devices/{device}", devices.Destroy)

		route.Get("/account", account.Show).Name("account")
		route.Put("/account/email", account.UpdateEmail)
		route.Put("/account/password", account.UpdatePassword)
		route.Get("/account/confirm/oidc", oauth.Confirm)
		route.Delete("/account/sessions", account.DestroyOtherSessions)
		route.Delete("/account/sessions/{session}", account.DestroySession)

		route.Post("/user/confirm-password", passkeys.ConfirmPassword)

		route.Put("/settings/oidc", settings.UpdateOIDC)
		route.Post("/settings/oidc/test", settings.TestOIDC)

		// Where the page was before it became part of Account.
		route.Get("/passkeys", func(*web.Request) *web.Response { return web.RedirectRoute("account") })

		route.Middleware(accounts.RequireOwner{}).Group(func(route *routing.Router) {
			route.Get(health.AdminPath, settings.Show).Name("admin")
			route.Get("/admin/people", people.Index).Name("people")

			// Where the pages were before Admin. Messages that were already sent link to /server-status.
			route.Get("/people", func(*web.Request) *web.Response { return web.RedirectRoute("people") })
			route.Get("/settings", func(*web.Request) *web.Response { return web.RedirectRoute("admin") })
			route.Get("/server-status", func(*web.Request) *web.Response { return web.RedirectRoute("admin") })

			route.Post("/people/invites", people.StoreInvite)
			route.Delete("/people/invites/{invite}", people.DestroyInvite)
			route.Post("/people/block/{user}", people.Block)
			route.Delete("/people/block/{user}", people.Unblock)
			route.Delete("/people/{user}", people.Destroy)
			route.Post("/people/restore/{user}", people.Restore)
			route.Post("/people/reset-links", people.StoreResetLink)
			route.Delete("/people/reset-links/{link}", people.DestroyResetLink)

			route.Put("/settings/messages", settings.UpdateMessages)
			route.Post("/settings/messages/test", settings.TestMessages).
				Middleware(middleware.ThrottlePer(5, 10*time.Minute).WithBucket("message-test"))
		})

		route.Get("/status", status.Show)
	})

	// The component gallery is a development tool.
	if cfg.App.Env != config.Production {
		route.Get("/design", design.Index)
		route.Get("/design/gallery", design.Show)
	}

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
