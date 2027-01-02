package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/pair"
)

func API(route *routing.Router, _ *config.Config) {
	route.Post("/pair", pair.Pair)
	route.Get("/agent/status", pair.Status)
	route.Get("/agent/events", pair.Events).Timeout(0)
	route.Post("/agent/heartbeat", pair.Heartbeat)
	route.Post("/agent/folders", pair.CreateFolder)
	route.Delete("/agent/folders/{folder}", pair.DeleteFolder)
}
