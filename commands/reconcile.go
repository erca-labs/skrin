package commands

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"go.laravel.com/console"

	"app/accounts"
	"app/services"
)

// ReconcileSync aligns Syncthing's configured devices and folders with Skrin's database.
type ReconcileSync struct{}

func (*ReconcileSync) Name() string { return "sync:reconcile" }
func (*ReconcileSync) Description() string {
	return "Reconcile Syncthing devices and folders with the database"
}

func (*ReconcileSync) Run(ctx context.Context, c *console.Console) error {
	svc := services.From(ctx)
	if err := accounts.ReconcileEngine(ctx, svc.Box, svc.Engine); err != nil {
		if errors.Is(err, accounts.ErrEngineUnavailable) {
			slog.WarnContext(ctx, "The sync engine is not reachable, so it was not reconciled.")
			fmt.Fprintln(c.Stdout(), "Sync engine is not reachable; skipping reconciliation.")
			return nil
		}
		return err
	}
	fmt.Fprintln(c.Stdout(), "Reconciled sync engine devices and folders.")
	return nil
}
