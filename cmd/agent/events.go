package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

const (
	defaultEventInitialBackoff    = 1 * time.Second
	defaultEventMaxBackoff        = 60 * time.Second
	defaultEventHealthyResetAfter = 30 * time.Second
	defaultEventIdleTimeout       = 60 * time.Second
	defaultEventHeaderTimeout     = 15 * time.Second

	disconnectedCheckInterval = 60 * time.Second
	connectedCheckInterval    = 5 * time.Minute
)

// serverEventWatcher maintains a persistent SSE connection to the Skrin server
// (/api/agent/events) so server-side folder changes trigger an immediate check
// instead of waiting for the fallback reconciliation timer.
type serverEventWatcher struct {
	credentials       func() (server, token string)
	client            *http.Client
	initialBackoff    time.Duration
	maxBackoff        time.Duration
	healthyResetAfter time.Duration
	idleTimeout       time.Duration

	connected atomic.Bool
}

func newServerEventWatcher(credentials func() (server, token string)) *serverEventWatcher {
	var transport *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = base.Clone()
	} else {
		transport = &http.Transport{}
	}
	transport.ResponseHeaderTimeout = defaultEventHeaderTimeout

	return &serverEventWatcher{
		credentials:       credentials,
		client:            &http.Client{Transport: transport},
		initialBackoff:    defaultEventInitialBackoff,
		maxBackoff:        defaultEventMaxBackoff,
		healthyResetAfter: defaultEventHealthyResetAfter,
		idleTimeout:       defaultEventIdleTimeout,
	}
}

// Connected reports whether the watcher currently holds an established event
// stream to the server.
func (w *serverEventWatcher) Connected() bool {
	return w.connected.Load()
}

// Run connects to /api/agent/events and reconnects with exponential backoff
// until ctx is canceled. It invokes onChange once a stream is established
// (catching up on anything missed while disconnected) and on every folder
// change event pushed by the server.
func (w *serverEventWatcher) Run(ctx context.Context, onChange func()) {
	defer func() {
		w.connected.Store(false)
		if w.client != nil {
			w.client.CloseIdleConnections()
		}
	}()

	backoff := w.initialBackoff
	for ctx.Err() == nil {
		connectedAt, _ := w.streamOnce(ctx, onChange)
		w.connected.Store(false)
		if ctx.Err() != nil {
			return
		}

		if !connectedAt.IsZero() && time.Since(connectedAt) >= w.healthyResetAfter {
			backoff = w.initialBackoff
		}
		if !sleepContext(ctx, backoff) {
			return
		}
		backoff = nextBackoff(backoff, w.maxBackoff)
	}
}

func (w *serverEventWatcher) streamOnce(ctx context.Context, onChange func()) (time.Time, error) {
	server, token := w.credentials()
	if strings.TrimSpace(server) == "" || strings.TrimSpace(token) == "" {
		return time.Time{}, errors.New("missing server credentials")
	}

	connCtx, connCancel := context.WithCancel(ctx)
	defer connCancel()

	req, err := http.NewRequestWithContext(connCtx, http.MethodGet, strings.TrimRight(server, "/")+"/api/agent/events", nil)
	if err != nil {
		return time.Time{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Cache-Control", "no-cache")

	client := w.client
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return time.Time{}, err
	}
	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusOK {
		return time.Time{}, fmt.Errorf("event stream returned %d", res.StatusCode)
	}
	if ct := strings.ToLower(res.Header.Get("Content-Type")); !strings.HasPrefix(ct, "text/event-stream") {
		return time.Time{}, fmt.Errorf("unexpected event stream content-type %q", res.Header.Get("Content-Type"))
	}

	var idleTimer *time.Timer
	if w.idleTimeout > 0 {
		idleTimer = time.AfterFunc(w.idleTimeout, func() {
			connCancel()
			_ = res.Body.Close()
		})
		defer idleTimer.Stop()
	}

	var (
		connectedAt time.Time
		eventName   string
		hasData     bool
	)
	scanner := bufio.NewScanner(res.Body)
	for scanner.Scan() {
		if idleTimer != nil {
			idleTimer.Reset(w.idleTimeout)
		}
		line := scanner.Text()
		if line == "" {
			if hasData {
				name := eventName
				if name == "" {
					name = "message"
				}
				switch name {
				case "connected":
					if connectedAt.IsZero() {
						connectedAt = time.Now()
					}
					w.connected.Store(true)
					if onChange != nil {
						onChange()
					}
				case "folders-changed", "update":
					if onChange != nil {
						onChange()
					}
				}
			}
			eventName = ""
			hasData = false
			continue
		}
		if strings.HasPrefix(line, ":") {
			// Keep-alive or comment line; timer was already reset above.
			continue
		}
		field, value, found := strings.Cut(line, ":")
		if !found {
			field = line
			value = ""
		} else {
			value = strings.TrimPrefix(value, " ")
		}
		switch field {
		case "event":
			eventName = value
		case "data":
			hasData = true
		}
	}

	return connectedAt, scanner.Err()
}

// runReconcileLoop runs reconcile immediately whenever reconcileNow fires,
// and periodically as a fallback: every disconnectedEvery while the server
// event stream is down or after a failed check, and every connectedEvery while
// the stream is connected and the last check succeeded (to keep device
// presence heartbeats fresh and catch any out-of-band changes).
func runReconcileLoop(
	ctx context.Context,
	reconcileNow <-chan struct{},
	streamConnected func() bool,
	disconnectedEvery time.Duration,
	connectedEvery time.Duration,
	reconcile func() error,
) {
	nextDelay := func(lastCheck time.Time, lastOK bool) time.Duration {
		if !lastOK || streamConnected == nil || !streamConnected() {
			return disconnectedEvery
		}
		remaining := connectedEvery - time.Since(lastCheck)
		if remaining <= 0 {
			return disconnectedEvery
		}
		return min(remaining, disconnectedEvery)
	}

	lastCheck := time.Now()
	lastOK := true
	timer := time.NewTimer(nextDelay(lastCheck, lastOK))
	defer timer.Stop()

	runCheck := func() {
		err := reconcile()
		lastCheck = time.Now()
		lastOK = err == nil
		timer.Reset(nextDelay(lastCheck, lastOK))
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-reconcileNow:
			timer.Stop()
			runCheck()
		case <-timer.C:
			if lastOK && streamConnected != nil && streamConnected() && time.Since(lastCheck) < connectedEvery {
				timer.Reset(nextDelay(lastCheck, lastOK))
				continue
			}
			runCheck()
		}
	}
}
