package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	defaultInitialBackoff    = 1 * time.Second
	defaultMaxBackoff        = 30 * time.Second
	defaultHealthyResetAfter = 30 * time.Second
	defaultStartupTimeout    = 15 * time.Second
	defaultPingInterval      = 250 * time.Millisecond
	defaultStopGrace         = 5 * time.Second
	maxLogLineBytes          = 64 * 1024
)

var secretLogPattern = regexp.MustCompile(`(?i)(--gui-apikey[=\s]+|STGUIAPIKEY=|X-API-Key:\s*)("?)([^\s"']+)("?)`)

type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (w *syncWriter) Write(p []byte) (int, error) {
	if w == nil || w.w == nil {
		return len(p), nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.w.Write(p)
}

type syncthingLogWriter struct {
	dst      io.Writer
	apiKey   string
	isStderr bool

	mu  sync.Mutex
	buf bytes.Buffer
}

func newSyncthingLogWriter(dst io.Writer, apiKey string, isStderr bool) *syncthingLogWriter {
	return &syncthingLogWriter{
		dst:      dst,
		apiKey:   apiKey,
		isStderr: isStderr,
	}
}

func (w *syncthingLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	total := len(p)
	for len(p) > 0 {
		idx := bytes.IndexByte(p, '\n')
		if idx >= 0 {
			w.buf.Write(p[:idx])
			w.emitLineLocked(w.buf.String())
			w.buf.Reset()
			p = p[idx+1:]
			continue
		}

		// Bound memory if a child emits an enormous line without newlines.
		space := maxLogLineBytes - w.buf.Len()
		if len(p) >= space {
			w.buf.Write(p[:space])
			w.emitLineLocked(w.buf.String())
			w.buf.Reset()
			p = p[space:]
			continue
		}
		w.buf.Write(p)
		break
	}

	return total, nil
}

func (w *syncthingLogWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.buf.Len() == 0 {
		return
	}
	w.emitLineLocked(w.buf.String())
	w.buf.Reset()
}

func (w *syncthingLogWriter) emitLineLocked(raw string) {
	line := strings.TrimRight(raw, "\r\n")
	if !shouldLogSyncthingLine(line, w.isStderr) {
		return
	}
	line = redactSyncthingSecrets(strings.TrimSpace(line), w.apiKey)
	if line == "" {
		return
	}
	_, _ = fmt.Fprintf(w.dst, "[syncthing] %s\n", line)
}

// shouldLogSyncthingLine keeps warnings, errors, panics, and unexpected stderr output
// while suppressing routine INFO/DEBUG chatter during normal operation.
func shouldLogSyncthingLine(line string, isStderr bool) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return false
	}
	fields := strings.Fields(trimmed)
	limit := min(len(fields), 5)
	for _, tok := range fields[:limit] {
		switch strings.ToUpper(tok) {
		case "WARNING", "WARNING:", "WARN", "WARN:", "WRN", "WRN:", "LEVEL=WARN", "LEVEL=WARNING",
			"ERROR", "ERROR:", "ERR", "ERR:", "LEVEL=ERROR",
			"FATAL", "FATAL:", "PANIC", "PANIC:":
			return true
		case "INFO", "INFO:", "INF", "INF:", "LEVEL=INFO",
			"DEBUG", "DEBUG:", "DBG", "DBG:", "LEVEL=DEBUG":
			return false
		}
	}
	return isStderr
}

// redactSyncthingSecrets removes the active API key and common CLI/header API key patterns.
func redactSyncthingSecrets(text, apiKey string) string {
	out := secretLogPattern.ReplaceAllString(text, "${1}${2}[REDACTED]${4}")
	if apiKey != "" {
		out = strings.ReplaceAll(out, apiKey, "[REDACTED]")
	}
	return out
}

type managedChild struct {
	cmd     *exec.Cmd
	done    chan struct{}
	waitErr error
}

func (c *managedChild) running() bool {
	if c == nil {
		return false
	}
	select {
	case <-c.done:
		return false
	default:
		return true
	}
}

func (c *managedChild) exitSummary() string {
	if c == nil {
		return "unknown"
	}
	if c.waitErr == nil {
		return "exit status 0"
	}
	return c.waitErr.Error()
}

func (s *Syncthing) currentAPIKey() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.apiKey
}

func (s *Syncthing) logf(format string, args ...any) {
	msg := redactSyncthingSecrets(fmt.Sprintf(format, args...), s.currentAPIKey())
	_, _ = fmt.Fprintf(s.logOut, "[syncthing] %s\n", msg)
}

func (s *Syncthing) startChild(ctx context.Context) (*managedChild, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.stopping || ctx.Err() != nil {
		return nil, context.Canceled
	}
	if s.child != nil && s.child.running() {
		return s.child, nil
	}
	if err := os.MkdirAll(s.homeDir, 0o700); err != nil {
		return nil, err
	}
	if s.apiKey == "" {
		key, err := loadOrCreateAPIKey(s.homeDir)
		if err != nil {
			return nil, err
		}
		s.apiKey = key
	}

	apiKey := s.apiKey
	addr := strings.TrimPrefix(strings.TrimPrefix(s.baseURL, "http://"), "https://")
	cmd := exec.Command(s.binary,
		"serve",
		"--no-browser",
		"--no-upgrade",
		"--home="+s.homeDir,
		"--gui-address="+addr,
		"--gui-apikey="+apiKey,
	)
	cmd.WaitDelay = 2 * time.Second

	stdoutW := newSyncthingLogWriter(s.logOut, apiKey, false)
	stderrW := newSyncthingLogWriter(s.logOut, apiKey, true)
	cmd.Stdout = stdoutW
	cmd.Stderr = stderrW

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start syncthing: %w", err)
	}

	child := &managedChild{
		cmd:  cmd,
		done: make(chan struct{}),
	}
	s.child = child

	go func() {
		err := cmd.Wait()
		stdoutW.Flush()
		stderrW.Flush()
		child.waitErr = err
		close(child.done)
	}()

	return child, nil
}

func (s *Syncthing) stopChild(child *managedChild) {
	if child == nil || child.cmd == nil || child.cmd.Process == nil {
		return
	}
	select {
	case <-child.done:
		return
	default:
	}

	_ = child.cmd.Process.Signal(os.Interrupt)
	timer := time.NewTimer(s.stopGrace)
	defer timer.Stop()

	select {
	case <-child.done:
		return
	case <-timer.C:
	}

	_ = child.cmd.Process.Kill()
	<-child.done
}

func (s *Syncthing) clearChild(child *managedChild) {
	s.mu.Lock()
	if s.child == child {
		s.child = nil
	}
	s.mu.Unlock()
}

// StartSupervisor keeps the configured Syncthing binary running in the background,
// restarting it with exponential backoff after unexpected exits.
// Whenever Syncthing becomes ready (on startup and after every restart),
// onReady is called asynchronously if non-nil.
// Stop() cancels the supervisor and stops the child process cleanly.
func (s *Syncthing) StartSupervisor(ctx context.Context, onReady func(context.Context)) error {
	if s.binary == "" {
		return errors.New("syncthing binary is not configured")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.supDone != nil {
		select {
		case <-s.supDone:
		default:
			return nil
		}
	}

	s.stopping = false
	supCtx, cancel := context.WithCancel(ctx)
	supDone := make(chan struct{})
	s.supCancel = cancel
	s.supDone = supDone

	go s.superviseLoop(supCtx, supDone, onReady)
	return nil
}

func (s *Syncthing) superviseLoop(ctx context.Context, supDone chan struct{}, onReady func(context.Context)) {
	defer close(supDone)

	backoff := s.initialBackoff
	attempt := 0
	externalReady := false

	for {
		if ctx.Err() != nil {
			return
		}

		// If an external Syncthing is already serving BaseURL, wait rather than competing for the port.
		if s.Ping(ctx) {
			if !externalReady {
				externalReady = true
				if onReady != nil {
					go onReady(ctx)
				}
			}
			if !sleepContext(ctx, s.externalPollInterval()) {
				return
			}
			continue
		}
		externalReady = false

		attempt++
		if attempt > 1 {
			s.logf("restarting syncthing (attempt %d)", attempt)
		}

		child, err := s.startChild(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			s.logf("failed to start syncthing: %v; retrying in %s", err, backoff)
			if !sleepContext(ctx, backoff) {
				return
			}
			backoff = nextBackoff(backoff, s.maxBackoff)
			continue
		}

		ready, readyAt, exited := s.waitForChildReady(ctx, child)
		if ctx.Err() != nil {
			s.stopChild(child)
			s.clearChild(child)
			return
		}

		if ready {
			if attempt > 1 {
				s.logf("syncthing is ready after restart (attempt %d)", attempt)
			}
			if onReady != nil {
				go onReady(ctx)
			}

			select {
			case <-ctx.Done():
				s.stopChild(child)
				s.clearChild(child)
				return
			case <-child.done:
				exited = true
			}
		}

		if !exited {
			s.stopChild(child)
			s.clearChild(child)
			return
		}

		s.clearChild(child)
		if ctx.Err() != nil {
			return
		}

		if ready && time.Since(readyAt) >= s.healthyResetAfter {
			backoff = s.initialBackoff
		}

		s.logf("syncthing exited unexpectedly (%s); restarting in %s", child.exitSummary(), backoff)

		if !sleepContext(ctx, backoff) {
			return
		}
		backoff = nextBackoff(backoff, s.maxBackoff)
	}
}

func (s *Syncthing) waitForChildReady(ctx context.Context, child *managedChild) (ready bool, readyAt time.Time, exited bool) {
	if s.Ping(ctx) {
		return true, time.Now(), false
	}

	pingTicker := time.NewTicker(s.pingInterval)
	defer pingTicker.Stop()

	startupTimer := time.NewTimer(s.startupTimeout)
	defer startupTimer.Stop()
	warnedSlow := false

	for {
		select {
		case <-ctx.Done():
			return false, time.Time{}, false
		case <-child.done:
			return false, time.Time{}, true
		case <-startupTimer.C:
			if !warnedSlow {
				warnedSlow = true
				s.logf("syncthing not ready after %s; continuing to wait", s.startupTimeout)
			}
		case <-pingTicker.C:
			if s.Ping(ctx) {
				return true, time.Now(), false
			}
		}
	}
}

func (s *Syncthing) externalPollInterval() time.Duration {
	return min(5*time.Second, max(s.pingInterval*8, s.pingInterval))
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func nextBackoff(current, limit time.Duration) time.Duration {
	next := current * 2
	if next <= 0 || next > limit {
		return limit
	}
	return next
}
