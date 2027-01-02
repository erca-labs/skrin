package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type folderActions struct {
	OnPause  func(paused bool) error
	OnMap    func(id int64, path string) error
	OnCreate func(name, kind, path string) error
	OnUnmap  func(id int64) error
	OnDelete func(id int64) error
	OnRetry  func(id int64) error
}

type folderStatus struct {
	folderMapping
	State      string `json:"state,omitempty"`
	Progress   int    `json:"progress"`
	NeedBytes  int64  `json:"need_bytes,omitempty"`
	NeedFiles  int64  `json:"need_files,omitempty"`
	SyncErrors int64  `json:"sync_errors,omitempty"`
	// Problems says what's wrong, with the first files by name.
	Problems []folderProblem `json:"problems,omitempty"`
}

type runtimeState struct {
	mu           sync.RWMutex
	serverURL    string
	deviceName   string
	syncDir      string
	connected    bool
	paused       bool
	lastSyncedAt time.Time
	folders      []folderMapping
	progress     map[string]folderProgress
	lastError    string
	subs         map[chan []byte]struct{}
}

func (rs *runtimeState) subscribe() (chan []byte, func()) {
	ch := make(chan []byte, 8)
	rs.mu.Lock()
	if rs.subs == nil {
		rs.subs = make(map[chan []byte]struct{})
	}
	rs.subs[ch] = struct{}{}
	rs.mu.Unlock()
	return ch, func() {
		rs.mu.Lock()
		delete(rs.subs, ch)
		rs.mu.Unlock()
	}
}

func (rs *runtimeState) notify() {
	data, err := json.Marshal(rs.snapshot())
	if err != nil {
		return
	}
	rs.mu.RLock()
	defer rs.mu.RUnlock()
	for ch := range rs.subs {
		select {
		case ch <- data:
		default:
		}
	}
}

func (rs *runtimeState) snapshot() map[string]any {
	rs.mu.RLock()
	defer rs.mu.RUnlock()

	last := ""
	if !rs.lastSyncedAt.IsZero() {
		last = rs.lastSyncedAt.UTC().Format(time.RFC3339)
	}
	enriched := make([]folderStatus, 0, len(rs.folders))
	for _, f := range rs.folders {
		item := folderStatus{folderMapping: f}
		if f.Path != "" {
			if rs.paused {
				item.State = "paused"
				item.Progress = 0
				if p, ok := rs.progress[f.FolderID]; ok {
					item.Progress = p.Progress
					item.NeedBytes = p.NeedBytes
					item.NeedFiles = p.NeedFiles
					item.SyncErrors = p.SyncErrors
					item.Problems = p.Problems
				}
			} else if p, ok := rs.progress[f.FolderID]; ok {
				item.State = p.State
				item.Progress = p.Progress
				item.NeedBytes = p.NeedBytes
				item.NeedFiles = p.NeedFiles
				item.SyncErrors = p.SyncErrors
				item.Problems = p.Problems
			}
		}
		enriched = append(enriched, item)
	}
	return map[string]any{
		"server_url":     rs.serverURL,
		"device_name":    rs.deviceName,
		"sync_dir":       rs.syncDir,
		"connected":      rs.connected,
		"paused":         rs.paused,
		"last_synced_at": last,
		"folders":        enriched,
		"last_error":     rs.lastError,
	}
}

type popoverServer struct {
	host         string
	passwordPath string
	srv          *http.Server
}

// servePopover binds the port before writing the password, so an agent that
// can't serve never replaces the password of the one that does.
func servePopover(addr *net.TCPAddr, dir string, state *runtimeState, actions folderActions) (*popoverServer, error) {
	listener, err := net.ListenTCP("tcp", addr)
	if err != nil {
		return nil, err
	}
	host := listener.Addr().String()
	passwordPath := filepath.Join(dir, "popover-"+host+".password")
	password, err := writePopoverPassword(passwordPath)
	if err != nil {
		_ = listener.Close()
		return nil, err
	}
	srv := &http.Server{Handler: newPopoverHandler(state, actions, host, password)}
	go func() {
		if err := srv.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintf(os.Stderr, "skrin-agent: status API stopped: %v\n", err)
		}
	}()
	return &popoverServer{host: host, passwordPath: passwordPath, srv: srv}, nil
}

// Close removes the password while the port is still held, then stops serving.
func (p *popoverServer) Close() {
	_ = os.Remove(p.passwordPath)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = p.srv.Shutdown(ctx)
}

// Publish a fresh, user-only credential after binding the listener. Rename
// replaces stale files without inheriting their permissions or following links.
func writePopoverPassword(path string) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".popover-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	password := rand.Text()
	_, err = f.WriteString(password)
	closeErr := f.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return "", err
	}
	return password, nil
}

func newPopoverHandler(state *runtimeState, actions folderActions, host, password string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(state.snapshot())
	})
	mux.HandleFunc("GET /api/events", func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")

		ch, unsub := state.subscribe()
		defer unsub()

		if initial, err := json.Marshal(state.snapshot()); err == nil {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", initial)
			flusher.Flush()
		}

		keepalive := time.NewTicker(25 * time.Second)
		defer keepalive.Stop()

		for {
			select {
			case <-r.Context().Done():
				return
			case msg := <-ch:
				_, _ = fmt.Fprintf(w, "data: %s\n\n", msg)
				flusher.Flush()
			case <-keepalive.C:
				_, _ = fmt.Fprint(w, ": keepalive\n\n")
				flusher.Flush()
			}
		}
	})
	mux.HandleFunc("POST /api/pause", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Paused bool `json:"paused"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		if actions.OnPause != nil {
			if err := actions.OnPause(body.Paused); err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(state.snapshot())
	})
	mux.HandleFunc("GET /api/folders/inspect", func(w http.ResponseWriter, r *http.Request) {
		raw := r.URL.Query().Get("path")
		if raw == "" {
			http.Error(w, "path is required", http.StatusBadRequest)
			return
		}
		abs, err := filepath.Abs(raw)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		entries, err := os.ReadDir(abs)
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"path":       abs,
				"exists":     false,
				"non_empty":  false,
				"item_count": 0,
			})
			return
		}
		count := 0
		for _, e := range entries {
			name := e.Name()
			if name == ".stignore" || name == ".stfolder" || name == ".DS_Store" || name == ".localized" {
				continue
			}
			count++
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"path":       abs,
			"exists":     true,
			"non_empty":  count > 0,
			"item_count": count,
		})
	})
	mux.HandleFunc("POST /api/folders/map", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID   int64  `json:"id"`
			Path string `json:"path"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		if body.ID <= 0 || body.Path == "" {
			http.Error(w, "id and path are required", http.StatusBadRequest)
			return
		}
		if actions.OnMap == nil {
			http.Error(w, "mapping not supported", http.StatusNotImplemented)
			return
		}
		if err := actions.OnMap(body.ID, body.Path); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(state.snapshot())
	})
	mux.HandleFunc("POST /api/folders/create", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name string `json:"name"`
			Kind string `json:"kind"`
			Path string `json:"path"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		if body.Name == "" || body.Path == "" {
			http.Error(w, "name and path are required", http.StatusBadRequest)
			return
		}
		if actions.OnCreate == nil {
			http.Error(w, "create not supported", http.StatusNotImplemented)
			return
		}
		if err := actions.OnCreate(body.Name, body.Kind, body.Path); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(state.snapshot())
	})
	mux.HandleFunc("POST /api/folders/unmap", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID int64 `json:"id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		if body.ID <= 0 {
			http.Error(w, "id is required", http.StatusBadRequest)
			return
		}
		if actions.OnUnmap == nil {
			http.Error(w, "unmap not supported", http.StatusNotImplemented)
			return
		}
		if err := actions.OnUnmap(body.ID); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(state.snapshot())
	})
	mux.HandleFunc("POST /api/folders/delete", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID int64 `json:"id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		if body.ID <= 0 {
			http.Error(w, "id is required", http.StatusBadRequest)
			return
		}
		if actions.OnDelete == nil {
			http.Error(w, "delete not supported", http.StatusNotImplemented)
			return
		}
		if err := actions.OnDelete(body.ID); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(state.snapshot())
	})
	mux.HandleFunc("POST /api/folders/retry", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID int64 `json:"id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		if body.ID <= 0 {
			http.Error(w, "id is required", http.StatusBadRequest)
			return
		}
		if actions.OnRetry == nil {
			http.Error(w, "retry not supported", http.StatusNotImplemented)
			return
		}
		if err := actions.OnRetry(body.ID); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(state.snapshot())
	})
	mux.HandleFunc("GET /", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = popoverTpl.Execute(w, state.snapshot())
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Frame-Options", "DENY")
		// Browsers can send cached Basic credentials automatically.
		origins := r.Header.Values("Origin")
		if r.Host != host || len(origins) > 1 || (len(origins) == 1 && origins[0] != "http://"+host) ||
			(r.Method == http.MethodPost && r.Header.Get("X-Skrin-Request") != "1") {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		user, pass, ok := r.BasicAuth()
		if !ok || user != "skrin" || password == "" || subtle.ConstantTimeCompare([]byte(pass), []byte(password)) != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="Skrin"`)
			http.Error(w, "authentication required", http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

var popoverTpl = template.Must(template.New("popover").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>Skrin Agent</title>
<style>
:root { color-scheme: light dark; --bg: light-dark(#f5f6f8,#121417); --card: light-dark(#fff,#1a1d22); --fg: light-dark(#191d26,#edf0f5); --muted: light-dark(#5a6273,#9aa3b5); --border: light-dark(#dde1e8,#2a2f38); --primary: light-dark(#3c4e7a,#97aee8); --pfg: light-dark(#f6f8fc,#111829); --up: light-dark(#26774d,#5cc28d); }
*{box-sizing:border-box} body{margin:0;padding:16px;background:var(--bg);color:var(--fg);font:14px/1.45 system-ui,-apple-system,sans-serif}
.card{max-width:340px;margin:0 auto;background:var(--card);border:1px solid var(--border);border-radius:12px;padding:16px;display:grid;gap:12px}
.head{display:flex;align-items:center;justify-content:space-between}
.wm{display:inline-flex;align-items:center;gap:8px;font-weight:700;font-size:17px;letter-spacing:-0.02em}
.dot{width:8px;height:8px;border-radius:99px;background:var(--up);display:inline-block}
.dot.off{background:transparent;border:1.5px solid var(--muted)}
.muted{color:var(--muted);font-size:13px}
ul{list-style:none;margin:0;padding:0;display:grid;gap:6px;border-top:1px solid var(--border);padding-top:10px}
li{display:flex;justify-content:space-between;font-size:13px}
.actions{display:flex;gap:8px}
button,a.btn{flex:1;padding:8px 12px;border-radius:8px;border:1px solid var(--border);background:var(--card);color:var(--fg);font:600 13px system-ui;text-align:center;text-decoration:none;cursor:pointer}
button.primary,a.primary{background:var(--primary);color:var(--pfg);border-color:var(--primary)}
</style>
</head>
<body>
<div class="card">
  <div class="head">
    <span class="wm">
      <svg width="20" height="20" viewBox="0 0 24 24" fill="currentColor" style="color:var(--primary)"><path d="M3.57 8.40A5 5 0 0 1 8.5 4.25h7A5 5 0 0 1 20.5 9.25v.96Q12 15.98 3.57 8.40Z"/><path d="M3.5 10.79Q12 17.47 20.5 12.39v2.36A5 5 0 0 1 15.5 19.75h-7a5 5 0 0 1-5-5Z"/></svg>
      skrin
    </span>
    <span class="muted"><span class="dot{{if not .connected}} off{{end}}"></span> {{if .paused}}Paused{{else if .connected}}Synced{{else}}Offline{{end}}</span>
  </div>
  <div class="muted">{{.device_name}} · {{.sync_dir}}</div>
  <ul>
    {{range .folders}}<li><span>{{.Name}}</span><span class="muted">{{.Role}}</span></li>{{end}}
  </ul>
  <div class="actions">
    <button id="toggle" type="button">{{if .paused}}Resume{{else}}Pause{{end}}</button>
    <a class="btn primary" href="{{.server_url}}" target="_blank" rel="noreferrer">Open Skrin</a>
  </div>
</div>
<script>
const btn = document.getElementById('toggle');
const paused = {{if .paused}}true{{else}}false{{end}};
btn.addEventListener('click', async () => {
  await fetch('/api/pause', { method: 'POST', headers: {'X-Skrin-Request':'1','Content-Type':'application/json'}, body: JSON.stringify({ paused: !paused }) });
  location.reload();
});
</script>
</body>
</html>`))
