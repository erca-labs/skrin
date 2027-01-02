package bootstrap

import (
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.laravel.com/web"
)

// quietRoutes answer pages, devices and probes that ask on their own, over and
// over. Only their failures are logged.
var quietRoutes = []string{
	"/api/agent/events",
	"/api/agent/heartbeat",
	"/api/agent/status",
	"/build/assets/{file}",
	"/folders/{folder}/thumb",
	"/ready",
	"/s/{slug}/ws",
	"/status",
	"/ws",
}

// logRequest writes one line for each request. It names the route's pattern,
// such as /reset/{token}, and never the address itself: that can hold a reset
// link, an invite or a share, which let anyone who reads the log in. The
// framework's own request lines hold the address, so they stay off.
func logRequest(r *web.Request, next web.Next) *web.Response {
	started := time.Now()
	res := next(r)

	method, route, status := r.Method, r.Route().URI, res.Status
	if status == 0 {
		status = http.StatusOK
	}
	if status < http.StatusBadRequest && isQuiet(method, route) {
		return res
	}
	if route == "" {
		route = "(none)"
	}

	// After the response, so a download's duration covers all of it.
	r.AfterResponse(func() {
		slog.InfoContext(r, "Request handled.",
			"method", method,
			"route", route,
			"status", status,
			"duration_ms", float64(time.Since(started).Microseconds())/1000,
		)
	})

	return res
}

func isQuiet(method, route string) bool {
	// An upload sends a PATCH for every chunk. The POST that starts it is logged.
	if method == http.MethodPatch && strings.HasSuffix(route, "/uploads/{upload}") {
		return true
	}

	return slices.Contains(quietRoutes, route)
}
