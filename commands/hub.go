// Package commands defines Skrin's console commands.
package commands

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/process"

	"app/datadir"
	"app/internal/engine"
	"app/internal/handover"
)

const stopGrace = 8 * time.Second

// All lists commands registered with Laravel for Go.
var All = []laravel.Command{
	&BackupDatabase{},
	&Box{},
	&CheckAlerts{},
	&CheckUpdates{},
	&PurgeThumbnails{},
	&PurgeTrash{},
	&PurgeUploads{},
	&ReconcileSync{},
	&ResetOwner{},
}

// Box prepares the data folder, runs migrations, starts the web server,
// queue worker, and (when configured) the local Syncthing sidecar.
type Box struct{}

func (*Box) Name() string        { return "box" }
func (*Box) Description() string { return "Prepare the data folder, migrate, and run Skrin" }
func (*Box) LongRunning() bool   { return true }

func (*Box) Run(ctx context.Context, c *console.Console) error {
	if err := datadir.Prepare(); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}

	runner := process.Timeout(0).Quietly().Stdout(c.Stdout()).Stderr(c.Stderr())
	parts := context.WithoutCancel(ctx)

	migrated, err := runner.Run(parts, self, "migrate", "--force")
	if err != nil {
		return err
	}
	if migrated.Failed() {
		return errors.New("migrations failed")
	}

	stopped := make(chan string, 2)
	var running []*process.Running
	start := func(name string) error {
		part, err := runner.Start(parts, self, name)
		if err != nil {
			return err
		}
		running = append(running, part)
		go func() {
			<-part.Done()
			stopped <- name
		}()
		return nil
	}

	// During a deploy the old Skrin still runs Syncthing and background work.
	// Serve pages at once, and take those over when it has stopped.
	marker := filepath.Join(os.TempDir(), fmt.Sprintf("skrin-standby-%d", os.Getpid()))
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		return err
	}
	defer func() { _ = os.Remove(marker) }()
	if err := os.Setenv(handover.MarkerEnv, marker); err != nil {
		return err
	}

	// Deferred before the parts are stopped, so the lock outlasts them.
	var lock *handover.Lock
	defer func() {
		if lock != nil {
			lock.Release()
		}
	}()
	var st *engine.Syncthing
	defer func() {
		if st != nil {
			st.Stop()
		}
	}()
	defer func() { stopAll(running) }()

	if ctx.Err() != nil {
		return nil
	}
	if err := start("serve"); err != nil {
		return err
	}

	waitCtx, stopWaiting := context.WithCancel(ctx)
	defer stopWaiting()
	type result struct {
		lock *handover.Lock
		err  error
	}
	acquired := make(chan result, 1)
	go func() {
		l, err := handover.Acquire(waitCtx, datadir.StateDir(), func() {
			slog.InfoContext(ctx, "Another Skrin runs sync. Waiting for it to stop.")
		})
		acquired <- result{l, err}
	}()
	select {
	case <-ctx.Done():
		return nil
	case name := <-stopped:
		return fmt.Errorf("%s stopped, so Skrin stops too", name)
	case r := <-acquired:
		if r.err != nil {
			return r.err
		}
		lock = r.lock
	}
	if err := os.Remove(marker); err != nil {
		return err
	}

	// Start supervised local Syncthing if a binary is configured in the container.
	reconcileNow := make(chan struct{}, 1)
	if bin := os.Getenv("SKRIN_SYNCTHING_BIN"); bin != "" {
		st = engine.NewSyncthing(engine.SyncthingConfig{
			BaseURL:   os.Getenv("SKRIN_SYNCTHING_URL"),
			APIKey:    os.Getenv("SKRIN_SYNCTHING_API_KEY"),
			Binary:    bin,
			HomeDir:   filepath.Join(datadir.StateDir(), ".skrin-syncthing"),
			LogOutput: syncthingLog{},
		})
		if err := st.StartSupervisor(parts, func(context.Context) {
			select {
			case reconcileNow <- struct{}{}:
			default:
			}
		}); err != nil {
			slog.WarnContext(ctx, "syncthing could not be started", "error", err)
		}
	}

	// The commands print for the person who runs them by hand. In here they are
	// quiet, and log what they did.
	background := func(args ...string) {
		result, err := runner.Run(ctx, self, append(args, "--quiet")...)
		switch {
		case ctx.Err() != nil:
		case err != nil:
			slog.ErrorContext(ctx, "a background command did not run", "command", args[0], "error", err)
		case result.Failed():
			slog.ErrorContext(ctx, "a background command failed", "command", args[0], "exit_code", result.ExitCode)
		}
	}

	// Reconcile Syncthing devices and folders with the database on startup,
	// whenever supervised Syncthing comes up, and periodically.
	go func() {
		runReconcile := func() {
			background("sync:reconcile")
		}
		if st == nil {
			runReconcile()
		}
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-reconcileNow:
				runReconcile()
			case <-ticker.C:
				runReconcile()
			}
		}
	}()

	// Check the server's health and send the owner's messages once a minute.
	// It runs on its own, so a slow webhook never holds up the rest.
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				background("alerts:check")
			}
		}
	}()

	// Back up the database once a day. It asks every hour, so a restart neither
	// adds a backup nor puts one off, and a failed one is soon tried again.
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			background("database:backup", "--daily")
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()

	// Look for a newer release once a day. Like the backup, it asks every hour.
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			background("updates:check", "--daily")
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()

	// Enforce 30-day Trash retention and 7-day abandoned upload cleanup, and
	// clean the picture cache, on startup and once per day.
	go func() {
		background("trash:purge")
		background("uploads:purge")
		background("thumbnails:purge")
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				background("trash:purge")
				background("uploads:purge")
				background("thumbnails:purge")
			}
		}
	}()

	if ctx.Err() != nil {
		return nil
	}
	if err := start("queue:work"); err != nil {
		return err
	}

	select {
	case <-ctx.Done():
		return nil
	case name := <-stopped:
		return fmt.Errorf("%s stopped, so Skrin stops too", name)
	}
}

// syncthingLog writes Syncthing's lines, and the supervisor's about it, to the
// log. Syncthing's routine lines are left out before they get here.
type syncthingLog struct{}

func (syncthingLog) Write(line []byte) (int, error) {
	slog.Warn(strings.TrimSpace(string(line)))

	return len(line), nil
}

func stopAll(running []*process.Running) {
	var wg sync.WaitGroup
	for _, part := range running {
		wg.Go(func() { _, _ = part.Stop(stopGrace) })
	}
	wg.Wait()
}
