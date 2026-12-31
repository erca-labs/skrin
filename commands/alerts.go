package commands

import (
	"context"
	"fmt"
	"time"

	"go.laravel.com/console"

	"app/health"
	"app/services"
)

// CheckAlerts measures the server once, updates its problems and sends the
// owner's messages. box runs it every minute while it holds the lock.
type CheckAlerts struct{}

func (*CheckAlerts) Name() string { return "alerts:check" }
func (*CheckAlerts) Description() string {
	return "Check the server's health and tell the owner about problems"
}

func (*CheckAlerts) Run(ctx context.Context, c *console.Console) error {
	if err := health.NewChecker(services.From(ctx)).Check(ctx, time.Now()); err != nil {
		// Only Skrin's own words: errors here never name files or the address.
		fmt.Fprintln(c.Stderr(), "Health check failed.")
		return err
	}

	return nil
}
