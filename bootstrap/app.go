package bootstrap

import (
	"context"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/inertia"
	"go.laravel.com/middleware"
	"go.laravel.com/web"

	passkeys "github.com/WendellAdriel/laravel-go-passkeys"

	"app/accounts"
	"app/commands"
	"app/database/migrations"
	"app/database/schema"
	"app/models"
	"app/resources"
	"app/routes"
	"app/services"
	"app/updates"
)

func Options() laravel.Options {
	// AuthorizeLogin below turns away blocked accounts only, so its refusal
	// can say so.
	passkeys.ErrLoginDenied.Message = accounts.BlockedMessage

	return laravel.Options{
		Routes: laravel.Routes{
			Web:    routes.Web,
			API:    routes.API,
			Bare:   routes.Bare,
			Health: "/up",
		},
		Packages: []laravel.Package{
			passkeys.New(func(cfg *passkeys.Config[models.User]) {
				cfg.Redirect = "/"
				// The passkey has verified, so the person may learn why.
				cfg.AuthorizeLogin = func(_ *web.Request, user *models.User, _ *passkeys.Passkey) bool {
					return !user.IsBlocked()
				}
			}),
		},
		// Leaves out blocked accounts for sessions and remember cookies.
		Users: []laravel.UserProvider{laravel.Users[models.User](models.Users{})},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			// A self-hosted box answers at whatever address its owner reaches it by.
			m.Remove(middleware.TrustHosts{})
			m.Proxies = config.ReadEnv(cfg.App.BasePath).List("TRUSTED_PROXIES")
			readOnlyInBackground(m.Web)
			// The framework logs requests itself while APP_ENV is local.
			if cfg.App.Env != config.Local {
				m.Global.Prepend(web.MiddlewareFunc(logRequest))
			}
			m.Web.Append(auth.Session[models.User]{})
			m.Web.Append(inertia.Middleware{Share: share, ErrorPage: "Error"})
		},
		Errors:     web.Errors{DontFlash: []string{"password", "webhook_url"}},
		Views:      resources.Views,
		Drivers:    []db.Driver{sqlite.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,
		Commands:   commands.All,
		Services:   laravel.BuildServices(services.New),
		Ticks: []laravel.Tick{
			{
				Name:        "realtime-engine-events",
				Every:       150 * time.Millisecond,
				Immediately: true,
				When:        func(host laravel.Host) bool { return host.IsServer() },
				Run: func(ctx context.Context) error {
					svc := services.From(ctx)
					if svc == nil || !svc.SyncConfigured {
						return nil
					}
					return svc.PollEngineEventsOnce(ctx, 2*time.Second)
				},
			},
			{
				// Close all active WebSocket connections and hub timers on graceful server shutdown.
				// A 100-year interval ensures this tick only runs via RunOnShutdown.
				Name:          "realtime-shutdown",
				Every:         100 * 365 * 24 * time.Hour,
				RunOnShutdown: true,
				When:          func(host laravel.Host) bool { return host.IsServer() },
				Run: func(ctx context.Context) error {
					if svc := services.From(ctx); svc != nil && svc.Realtime != nil {
						svc.Realtime.Close()
					}
					return nil
				},
			},
		},
	}
}

type sidebarFolder struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type realtimeCursor struct {
	Seq      uint64 `json:"seq"`
	ServerID string `json:"server_id"`
}

// share gives every page what the sidebar shows: the folders, and for the owner whether there is a newer Skrin. It's read
// after the handler, so a change it made shows. The realtime cursor is captured eagerly before the handler runs so the
// first WebSocket connection can replay any changes that occurred between page queries and socket subscription.
func share(r *web.Request) (inertia.Props, error) {
	props := inertia.Props{
		"sidebarFolders": inertia.Lazy(func(ctx context.Context) ([]sidebarFolder, error) {
			current := models.CurrentUser(r)
			if current == nil {
				return nil, nil
			}
			accessible, err := accounts.ListAccessibleFolders(ctx, current)
			if err != nil {
				return nil, err
			}
			folders := make([]sidebarFolder, 0, len(accessible))
			for _, a := range accessible {
				folders = append(folders, sidebarFolder{ID: a.Folder.ID, Name: a.Folder.Name, Kind: a.Folder.Kind})
			}

			return folders, nil
		}),
		"updateAvailable": inertia.Lazy(func(ctx context.Context) (bool, error) {
			current := models.CurrentUser(r)
			if current == nil || !current.IsOwner() {
				return false, nil
			}
			update, err := updates.Load(ctx, services.From(r).UpdateChecks, time.Now())

			return update.State == updates.Available, err
		}),
	}
	if svc := services.From(r); svc != nil && svc.Realtime != nil {
		seq, serverID := svc.Realtime.Snapshot()
		props["realtime"] = realtimeCursor{Seq: seq, ServerID: serverID}
	}
	return props, nil
}
