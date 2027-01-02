package engine

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSyncthingPollEventsAnchorAndNormalize(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/events" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("X-API-Key") != "secret-key" {
			http.Error(w, "unauthorized", http.StatusForbidden)
			return
		}
		calls++
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("since") == "0" {
			if r.URL.Query().Get("limit") != "1" || r.URL.Query().Get("timeout") != "0" {
				t.Errorf("unexpected anchor query: %s", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 40, "type": "StateChanged", "data": map[string]any{"folder": "skrin-1", "to": "idle"}},
			})
			return
		}

		if r.URL.Query().Get("since") != "40" {
			t.Errorf("since = %q, want 40", r.URL.Query().Get("since"))
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"id": 41, "type": "ItemFinished", "data": map[string]any{"folder": "skrin-1", "item": "docs/notes.pdf", "action": "update", "error": nil}},
			{"id": 42, "type": "ItemFinished", "data": map[string]any{"folder": "skrin-1", "item": "broken.pdf", "action": "update", "error": "disk full"}},
			{"id": 43, "type": "RemoteChangeDetected", "data": map[string]any{"folder": "skrin-1", "path": "photos/beach.jpg", "action": "added"}},
			{"id": 44, "type": "LocalChangeDetected", "data": map[string]any{"folder": "skrin-2", "path": "old.txt", "action": "deleted"}},
			{"id": 45, "type": "LocalIndexUpdated", "data": map[string]any{"folder": "skrin-2", "filenames": []string{"a.txt", "sub\\b.txt"}}},
			{"id": 46, "type": "DeviceConnected", "data": map[string]any{"id": "MAC-DEV-1"}},
			{"id": 47, "type": "DeviceDisconnected", "data": map[string]any{"id": "MAC-DEV-2"}},
			{"id": 48, "type": "StateChanged", "data": map[string]any{"folder": "skrin-1", "to": "syncing"}},
		})
	}))
	defer srv.Close()

	st := NewSyncthing(SyncthingConfig{BaseURL: srv.URL, APIKey: "secret-key"})

	// First call anchors cursor to 40 without returning historical events.
	events, cursor, err := st.PollEvents(t.Context(), 0, 2*time.Second)
	if err != nil {
		t.Fatalf("anchor PollEvents error: %v", err)
	}
	if len(events) != 0 || cursor != 40 {
		t.Fatalf("anchor = (%d events, cursor %d), want (0, 40)", len(events), cursor)
	}

	// Second call reads and normalizes events after 40 (skipping errored ItemFinished #42).
	events, cursor, err = st.PollEvents(t.Context(), cursor, 2*time.Second)
	if err != nil {
		t.Fatalf("PollEvents error: %v", err)
	}
	if cursor != 48 {
		t.Fatalf("cursor = %d, want 48", cursor)
	}
	if len(events) != 7 {
		t.Fatalf("got %d normalized events, want 7: %+v", len(events), events)
	}
	if events[0].Kind != EventFilesChanged || events[0].FolderID != "skrin-1" || events[0].Paths[0] != "docs/notes.pdf" {
		t.Fatalf("unexpected event[0]: %+v", events[0])
	}
	if events[1].Kind != EventFilesChanged || events[1].Action != "added" || events[1].Paths[0] != "photos/beach.jpg" {
		t.Fatalf("unexpected event[1]: %+v", events[1])
	}
	if events[2].Kind != EventFilesChanged || events[2].Action != "removed" || events[2].Paths[0] != "old.txt" {
		t.Fatalf("unexpected event[2]: %+v", events[2])
	}
	if events[3].Kind != EventFilesChanged || len(events[3].Paths) != 2 || events[3].Paths[1] != "sub/b.txt" {
		t.Fatalf("unexpected event[3]: %+v", events[3])
	}
	if events[4].Kind != EventDeviceConnected || events[4].DeviceID != "MAC-DEV-1" {
		t.Fatalf("unexpected event[4]: %+v", events[4])
	}
	if events[5].Kind != EventDeviceDisconnected || events[5].DeviceID != "MAC-DEV-2" {
		t.Fatalf("unexpected event[5]: %+v", events[5])
	}
	if events[6].Kind != EventFolderStatus || events[6].State != "syncing" {
		t.Fatalf("unexpected event[6]: %+v", events[6])
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
}
