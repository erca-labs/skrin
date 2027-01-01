package commands

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"time"

	"go.laravel.com/console"

	"app/internal/version"
	"app/services"
	"app/updates"
)

// CheckUpdates asks GitHub for the newest release of the server, for the Server tab under Admin. box runs it with --daily once an
// hour.
type CheckUpdates struct {
	daily bool
}

func (*CheckUpdates) Name() string        { return "updates:check" }
func (*CheckUpdates) Description() string { return "Look for a newer release of Skrin" }

func (u *CheckUpdates) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&u.daily, "daily", false, "Only when the last check is a day old, and not when SKRIN_UPDATE_CHECKS is false")
}

func (u *CheckUpdates) Run(ctx context.Context, c *console.Console) error {
	now := time.Now()
	if u.daily {
		if !services.From(ctx).UpdateChecks {
			return nil
		}
		if due, err := updates.Due(ctx, now); err != nil || !due {
			return err
		}
	}

	latest, err := updates.Check(ctx, updates.ReleasesURL, now)
	if err != nil {
		if u.daily {
			// Not a failure of the server: it may not reach the internet at all. It tries again in an hour.
			slog.InfoContext(ctx, "Could not check for updates.", "error", err)
			return nil
		}
		return err
	}
	fmt.Fprintf(c.Stdout(), "The newest release is %s. This is %s.\n", latest, version.Label())

	return nil
}
