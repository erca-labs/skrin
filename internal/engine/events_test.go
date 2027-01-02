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
		// Filtered and unfiltered streams have separate numbering in Syncthing:
		// anchor MUST include the same events= filter as subsequent polls.
		if r.URL.Query().Get("events") != syncthingEventTypes {
			t.Errorf("events filter = %q, want %q", r.URL.Query().Get("events"), syncthingEventTypes)
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 999, "type": "ConfigSaved", "data": map[string]any{}},
			})
			return
		}

		if r.URL.Query().Get("limit") == "1" {
			if r.URL.Query().Get("since") != "0" || r.URL.Query().Get("timeout") != "0" {
				t.Errorf("unexpected anchor query: %s", r.URL.RawQuery)
			}
			// Return empty anchor to verify cursor 0 is distinguished from uninitialized (-1).
			_ = json.NewEncoder(w).Encode([]map[string]any{})
			return
		}

		if r.URL.Query().Get("since") != "0" {
			t.Errorf("since = %q, want 0", r.URL.Query().Get("since"))
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"id": 1, "type": "ItemFinished", "data": map[string]any{"folder": "skrin-1", "item": "docs/notes.pdf", "action": "update", "error": nil}},
			{"id": 2, "type": "ItemFinished", "data": map[string]any{"folder": "skrin-1", "item": "broken.pdf", "action": "update", "error": "disk full"}},
			{"id": 3, "type": "RemoteChangeDetected", "data": map[string]any{"folder": "skrin-1", "path": " note.txt", "action": "added"}},
			{"id": 4, "type": "LocalChangeDetected", "data": map[string]any{"folder": "skrin-2", "path": "..notes.txt", "action": "deleted"}},
			{"id": 5, "type": "LocalIndexUpdated", "data": map[string]any{"folder": "skrin-2", "filenames": []string{"a.txt", "sub\\b.txt", "../escape.txt"}}},
			{"id": 6, "type": "DeviceConnected", "data": map[string]any{"id": "MAC-DEV-1"}},
			{"id": 7, "type": "DeviceDisconnected", "data": map[string]any{"id": "MAC-DEV-2"}},
			{"id": 8, "type": "StateChanged", "data": map[string]any{"folder": "skrin-1", "to": "syncing"}},
		})
	}))
	defer srv.Close()

	st := NewSyncthing(SyncthingConfig{BaseURL: srv.URL, APIKey: "secret-key"})

	// First call with since=-1 anchors using the filtered stream; empty stream returns cursor 0.
	events, cursor, err := st.PollEvents(t.Context(), -1, 2*time.Second)
	if err != nil {
		t.Fatalf("anchor PollEvents error: %v", err)
	}
	if len(events) != 0 || cursor != 0 {
		t.Fatalf("anchor = (%d events, cursor %d), want (0, 0)", len(events), cursor)
	}

	// Second call with cursor 0 polls real events (does NOT re-anchor and discard events).
	events, cursor, err = st.PollEvents(t.Context(), cursor, 2*time.Second)
	if err != nil {
		t.Fatalf("PollEvents error: %v", err)
	}
	if cursor != 8 {
		t.Fatalf("cursor = %d, want 8", cursor)
	}
	if len(events) != 7 {
		t.Fatalf("got %d normalized events, want 7: %+v", len(events), events)
	}
	if events[0].Kind != EventFilesChanged || events[0].FolderID != "skrin-1" || events[0].Paths[0] != "docs/notes.pdf" {
		t.Fatalf("unexpected event[0]: %+v", events[0])
	}
	// Leading space in filename must be preserved.
	if events[1].Kind != EventFilesChanged || events[1].Action != "added" || events[1].Paths[0] != " note.txt" {
		t.Fatalf("unexpected event[1]: %+v", events[1])
	}
	// Leading ".." in filename like "..notes.txt" must be accepted (only ".." / "../" rejected).
	if events[2].Kind != EventFilesChanged || events[2].Action != "removed" || events[2].Paths[0] != "..notes.txt" {
		t.Fatalf("unexpected event[2]: %+v", events[2])
	}
	// "../escape.txt" must be filtered out of LocalIndexUpdated.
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
