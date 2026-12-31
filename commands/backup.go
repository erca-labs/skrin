package commands

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"time"

	"go.laravel.com/console"
	"go.laravel.com/db"

	"app/internal/dbbackup"
	"app/services"
)

// BackupDatabase copies the database to .backups in the state folder while
// Skrin runs. box runs it with --daily once an hour.
type BackupDatabase struct {
	daily bool
}

func (*BackupDatabase) Name() string { return "database:backup" }
func (*BackupDatabase) Description() string {
	return "Back up the database while Skrin runs, and check the copy"
}

func (b *BackupDatabase) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&b.daily, "daily", false, "Only when the last backup is a day old, and not when SKRIN_DATABASE_BACKUPS is false")
}

func (b *BackupDatabase) Run(ctx context.Context, c *console.Console) error {
	svc := services.From(ctx)
	state := svc.Box.StateRoot()
	now := time.Now()
	if b.daily {
		if !svc.DatabaseBackups {
			return nil
		}
		if due, err := dbbackup.Due(state, now); err != nil || !due {
			return err
		}
	}

	source, err := db.SelectOne[string](ctx, "select file from pragma_database_list where name = 'main'")
	if err != nil {
		return err
	}
	if source == "" {
		return errors.New("the database isn't kept in a file, so there is nothing to back up")
	}
	path, err := dbbackup.Run(ctx, source, state, now)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.Stdout(), "Backed up the database to %s, and checked the copy.\n", path)
	slog.InfoContext(ctx, "Backed up the database.", "path", path)

	return nil
}
