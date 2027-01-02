package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Syncthing gives the number of files twice, and lists a file that can be
// neither read nor replaced twice.
func TestFolderProgressNamesEachFileOnce(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("folder") != "skrin-1" {
			t.Errorf("folder = %q", r.URL.Query().Get("folder"))
		}
		switch r.URL.Path {
		case "/rest/db/status":
			_, _ = w.Write([]byte(`{"state":"idle","errors":3,"pullErrors":3,"error":""}`))
		case "/rest/folder/errors":
			_, _ = w.Write([]byte(`{"errors":[
				{"path":"Taxes/2026.pdf","error":"scan: open /Users/pat/Downloads/Taxes/2026.pdf: permission denied"},
				{"path":"Taxes/2026.pdf","error":"syncing: finishing: permission denied"},
				{"path":"film.mov","error":"syncing: something new"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p, err := newLocalSyncthing(t.TempDir(), srv.URL, "k").FolderProgress(t.Context(), "skrin-1")
	if err != nil {
		t.Fatal(err)
	}
	if p.SyncErrors != 2 || len(p.Problems) != 2 {
		t.Fatalf("%d files, problems %+v, want 2 of each", p.SyncErrors, p.Problems)
	}
	if first := p.Problems[0]; first.Path != "Taxes/2026.pdf" || !strings.Contains(first.Message, "Sharing & Permissions") {
		t.Errorf("first problem = %+v", first)
	}
	// An error we have no words for is still shown.
	if second := p.Problems[1]; !strings.HasSuffix(second.Message, "The reason given was: something new") {
		t.Errorf("second problem = %+v", second)
	}

	state := &runtimeState{
		folders:  []folderMapping{{ID: 1, FolderID: "skrin-1", Path: "/Users/pat/Downloads"}},
		progress: map[string]folderProgress{"skrin-1": p},
	}
	for _, paused := range []bool{false, true} {
		state.paused = paused
		data, err := json.Marshal(state.snapshot())
		if err != nil || !strings.Contains(string(data), `"problems":[{"path":"Taxes/2026.pdf","message":`) {
			t.Errorf("paused %v: status = %s, err = %v", paused, data, err)
		}
	}
}

func TestFolderProgressSaysWhyAFolderStopped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"state":"error","errors":0,"pullErrors":0,"error":"folder path missing"}`))
	}))
	defer srv.Close()

	p, err := newLocalSyncthing(t.TempDir(), srv.URL, "k").FolderProgress(t.Context(), "skrin-1")
	if err != nil {
		t.Fatal(err)
	}
	if p.SyncErrors != 0 || len(p.Problems) != 1 || p.Problems[0].Path != "" ||
		!strings.Contains(p.Problems[0].Message, "can’t find this folder") {
		t.Fatalf("progress = %+v", p)
	}
}

// Every retry has to change the setting, or Syncthing would do nothing.
func TestRetryFolderChangesTheSettingEachTime(t *testing.T) {
	pause := 0
	var sent []int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch {
			var body map[string]int
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body) != 1 {
				t.Errorf("body = %v, err = %v", body, err)
			}
			pause = body["pullerPauseS"]
			sent = append(sent, pause)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]int{"pullerPauseS": pause})
	}))
	defer srv.Close()
	st := newLocalSyncthing(t.TempDir(), srv.URL, "k")

	for range 2 {
		if err := st.RetryFolder(t.Context(), "skrin-1"); err != nil {
			t.Fatal(err)
		}
	}
	if len(sent) != 2 || sent[0] != 60 || sent[1] != 0 {
		t.Fatalf("sent %v, want 60 and then 0", sent)
	}
}
