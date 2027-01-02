package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"strings"
	"time"
)

const syncthingEventTypes = "ItemFinished,LocalChangeDetected,RemoteChangeDetected,LocalIndexUpdated,StateChanged,DeviceConnected,DeviceDisconnected"

type rawSyncthingEvent struct {
	ID   int64           `json:"id"`
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

// PollEvents long-polls Syncthing's /rest/events endpoint and translates events into
// engine-agnostic Event values. When since < 0, it anchors to the latest event ID
// of the filtered stream without replaying historical events from before Skrin started listening.
func (s *Syncthing) PollEvents(ctx context.Context, since int64, timeout time.Duration) ([]Event, int64, error) {
	if s == nil {
		return nil, since, nil
	}

	anchoring := since < 0
	var endpoint string
	if anchoring {
		// Use the same events= filter as subsequent polls because Syncthing numbers
		// event IDs independently per filter subscription.
		endpoint = fmt.Sprintf("/rest/events?since=0&limit=1&timeout=0&events=%s", syncthingEventTypes)
	} else {
		secs := max(1, int(timeout.Seconds()))
		endpoint = fmt.Sprintf("/rest/events?since=%d&timeout=%d&events=%s", since, secs, syncthingEventTypes)
	}

	req, err := s.newRequest(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, since, err
	}

	clientTimeout := 10 * time.Second
	if !anchoring && timeout > 0 {
		clientTimeout = timeout + 10*time.Second
	}
	client := &http.Client{
		Timeout:   clientTimeout,
		Transport: s.client.Transport,
	}

	res, err := client.Do(req)
	if err != nil {
		return nil, since, err
	}
	defer func() { _ = res.Body.Close() }()

	if res.StatusCode >= 300 {
		return nil, since, &statusError{method: http.MethodGet, path: endpoint, status: res.StatusCode}
	}

	var rawEvents []rawSyncthingEvent
	if err := json.NewDecoder(res.Body).Decode(&rawEvents); err != nil {
		return nil, since, err
	}

	cursor := since
	if anchoring {
		cursor = 0
		for _, ev := range rawEvents {
			if ev.ID > cursor {
				cursor = ev.ID
			}
		}
		return nil, cursor, nil
	}

	events := make([]Event, 0, len(rawEvents))
	for _, raw := range rawEvents {
		if raw.ID > cursor {
			cursor = raw.ID
		}
		if normalized, ok := normalizeSyncthingEvent(raw); ok {
			events = append(events, normalized)
		}
	}

	return events, cursor, nil
}

func normalizeSyncthingEvent(raw rawSyncthingEvent) (Event, bool) {
	switch raw.Type {
	case "ItemFinished":
		var data struct {
			Folder string  `json:"folder"`
			Item   string  `json:"item"`
			Action string  `json:"action"`
			Error  *string `json:"error"`
		}
		if err := json.Unmarshal(raw.Data, &data); err != nil {
			return Event{}, false
		}
		if data.Folder == "" || (data.Error != nil && *data.Error != "") {
			return Event{}, false
		}
		p := cleanEventPath(data.Item)
		if p == "" {
			return Event{}, false
		}
		return Event{
			ID:       raw.ID,
			Kind:     EventFilesChanged,
			FolderID: data.Folder,
			Paths:    []string{p},
			Action:   normalizeEventAction(data.Action),
		}, true

	case "LocalChangeDetected", "RemoteChangeDetected":
		var data struct {
			Folder string `json:"folder"`
			Path   string `json:"path"`
			Action string `json:"action"`
		}
		if err := json.Unmarshal(raw.Data, &data); err != nil {
			return Event{}, false
		}
		p := cleanEventPath(data.Path)
		if data.Folder == "" || p == "" {
			return Event{}, false
		}
		return Event{
			ID:       raw.ID,
			Kind:     EventFilesChanged,
			FolderID: data.Folder,
			Paths:    []string{p},
			Action:   normalizeEventAction(data.Action),
		}, true

	case "LocalIndexUpdated":
		var data struct {
			Folder    string   `json:"folder"`
			Filenames []string `json:"filenames"`
		}
		if err := json.Unmarshal(raw.Data, &data); err != nil {
			return Event{}, false
		}
		if data.Folder == "" || len(data.Filenames) == 0 {
			return Event{}, false
		}
		paths := make([]string, 0, len(data.Filenames))
		for _, f := range data.Filenames {
			if p := cleanEventPath(f); p != "" {
				paths = append(paths, p)
			}
		}
		if len(paths) == 0 {
			return Event{}, false
		}
		return Event{
			ID:       raw.ID,
			Kind:     EventFilesChanged,
			FolderID: data.Folder,
			Paths:    paths,
			Action:   "changed",
		}, true

	case "StateChanged":
		var data struct {
			Folder string `json:"folder"`
			To     string `json:"to"`
		}
		if err := json.Unmarshal(raw.Data, &data); err != nil || data.Folder == "" {
			return Event{}, false
		}
		return Event{
			ID:       raw.ID,
			Kind:     EventFolderStatus,
			FolderID: data.Folder,
			State:    data.To,
		}, true

	case "DeviceConnected":
		var data struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw.Data, &data); err != nil || data.ID == "" {
			return Event{}, false
		}
		return Event{
			ID:       raw.ID,
			Kind:     EventDeviceConnected,
			DeviceID: data.ID,
		}, true

	case "DeviceDisconnected":
		var data struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw.Data, &data); err != nil || data.ID == "" {
			return Event{}, false
		}
		return Event{
			ID:       raw.ID,
			Kind:     EventDeviceDisconnected,
			DeviceID: data.ID,
		}, true

	default:
		return Event{}, false
	}
}

func cleanEventPath(raw string) string {
	s := strings.ReplaceAll(raw, "\\", "/")
	s = strings.TrimPrefix(s, "/")
	if s == "" || strings.ContainsRune(s, '\x00') {
		return ""
	}
	cleaned := path.Clean(s)
	if cleaned == "." || cleaned == "" || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return ""
	}
	return cleaned
}

func normalizeEventAction(action string) string {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "added":
		return "added"
	case "deleted", "delete", "removed":
		return "removed"
	case "modified", "update", "metadata":
		return "changed"
	default:
		return "changed"
	}
}
