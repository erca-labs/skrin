// Package status reports live sync-engine health and unresolved conflict counts.
package status

import (
	"context"
	"net/http"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/accounts"
	"app/internal/handover"
	"app/models"
	"app/services"
)

func Show(r *web.Request) *web.Response {
	current := models.CurrentUser(r)
	accessible, err := accounts.ListAccessibleFolders(r, current)
	if err != nil {
		return web.Fail(err)
	}

	svc := services.From(r)
	engineRunning := svc.Engine.Ping(r)

	// An open Home page asks every 30 seconds, so files are only counted again
	// when the engine says that something in the folder changed.
	engineCtx, cancel := context.WithTimeout(r, 5*time.Second)
	defer cancel()
	conflictsCount := 0
	for _, a := range accessible {
		if !a.CanEdit() {
			continue
		}
		root, err := svc.Box.FolderRoot(a.Folder.DiskPath)
		if err != nil {
			continue
		}
		var sequence int64
		if engineRunning {
			if folder, err := svc.Engine.FolderStatus(engineCtx, accounts.FolderKey(a.Folder.ID)); err == nil {
				sequence = folder.Sequence
			}
		}
		if stats, err := svc.Box.StatsAt(r, root, sequence); err == nil {
			conflictsCount += stats.Conflicts()
		}
	}

	return web.JSON(map[string]any{
		"engine_running":  engineRunning,
		"conflicts_count": conflictsCount,
	})
}

// Ready reports whether the database and sync engine are both reachable.
// It requires no sign-in and returns 200 when ready or 503 otherwise. A Skrin
// waiting to take over sync is ready without an engine: the one it replaces
// stops only once it is.
func Ready(r *web.Request) *web.Response {
	checkCtx, cancel := context.WithTimeout(r, 2*time.Second)
	defer cancel()

	dbOK := false
	if one, err := db.SelectOne[int](checkCtx, "SELECT 1"); err == nil && one == 1 {
		dbOK = true
	}

	svc := services.From(r)
	syncOK := svc != nil && svc.Engine != nil && svc.Engine.Ping(checkCtx)

	ok := dbOK && (syncOK || handover.Standby())
	code := http.StatusOK
	if !ok {
		code = http.StatusServiceUnavailable
	}

	return web.JSON(map[string]bool{
		"ok":       ok,
		"database": dbOK,
		"sync":     syncOK,
	}).WithStatus(code).WithHeader("Cache-Control", "no-store")
}
