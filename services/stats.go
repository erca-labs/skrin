package services

import (
	"context"

	"go.laravel.com/inertia"

	"app/internal/storage"
)

// StatsProp returns a prop made from the stats of the given folder roots. It
// comes with the page when every folder has been counted before. Otherwise the
// page renders first, and loads the prop once the folders have been walked.
func (s *Services) StatsProp[T any](roots []string, build func(stats map[string]storage.FolderStats) T) *inertia.Prop {
	load := func(ctx context.Context) (T, error) {
		return build(s.Box.StatsAll(ctx, roots)), ctx.Err()
	}
	if s.Box.HasStats(roots...) {
		return inertia.Lazy(load)
	}

	return inertia.Defer(load)
}
