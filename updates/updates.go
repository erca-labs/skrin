// Package updates looks for newer releases of Skrin's server, and remembers the newest one for the Server tab under Admin.
// It only tells the owner: the server never updates itself.
package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"app/internal/version"
	"app/settings"
)

// ReleasesURL lists the newest releases of both the server and the Mac app. GitHub's own "latest" release is always
// the Mac app's, since installed apps look for updates there.
const ReleasesURL = "https://api.github.com/repos/erca-labs/skrin/releases?per_page=100"

const releasePage = "https://github.com/erca-labs/skrin/releases/tag/v"

// settingKey is the setting that carries the answer from the command to the web server, which runs in another process.
const settingKey = "latest_server_release"

const (
	checkEvery = 24 * time.Hour
	// checkStale is how old the last answer may get before the page stops saying that Skrin is up to date.
	checkStale = 3 * 24 * time.Hour
	timeout    = 10 * time.Second
	maxAnswer  = 8 << 20
)

// found is the last answer.
type found struct {
	Version   string    `json:"version"`
	CheckedAt time.Time `json:"checked_at"`
}

// State says what is known about updates.
type State string

const (
	// Available means that there is a newer release than the one running.
	Available State = "available"
	// Current means that the newest release is running.
	Current State = "current"
	// Unknown means that no check has worked lately, or none yet.
	Unknown State = "unknown"
	// Off means that SKRIN_UPDATE_CHECKS is false.
	Off State = "off"
	// Unreleased means that this build isn't a release, so there is nothing to compare.
	Unreleased State = "unreleased"
)

// View is what the Server tab shows.
type View struct {
	State State `json:"state"`
	// Latest and URL are set when an update is available.
	Latest    string     `json:"latest"`
	URL       string     `json:"url"`
	CheckedAt *time.Time `json:"checked_at"`
}

// Load compares the running version with the last answer. It never asks GitHub.
func Load(ctx context.Context, enabled bool, now time.Time) (View, error) {
	running, ok := version.Parse(version.Current)
	if !ok {
		return View{State: Unreleased}, nil
	}
	if !enabled {
		return View{State: Off}, nil
	}
	last, latest, ok, err := load(ctx)
	if err != nil {
		return View{}, err
	}
	if !ok {
		return View{State: Unknown}, nil
	}

	view := View{State: Current, CheckedAt: &last.CheckedAt}
	switch {
	case latest.NewerThan(running):
		view.State, view.Latest, view.URL = Available, latest.String(), releasePage+latest.String()
	case now.Sub(last.CheckedAt) > checkStale:
		view.State = Unknown
	}

	return view, nil
}

// Due reports whether the automatic check should run: for a release, a day after the last answer.
func Due(ctx context.Context, now time.Time) (bool, error) {
	if _, ok := version.Parse(version.Current); !ok {
		return false, nil
	}
	last, _, ok, err := load(ctx)
	if err != nil {
		return false, err
	}

	return !ok || now.Sub(last.CheckedAt) >= checkEvery, nil
}

// Check asks url for the newest release and remembers it. The request says nothing about this server.
func Check(ctx context.Context, url string, now time.Time) (version.Release, error) {
	latest, err := fetch(ctx, url)
	if err != nil {
		return version.Release{}, err
	}
	raw, err := json.Marshal(found{Version: latest.String(), CheckedAt: now.UTC()})
	if err != nil {
		return version.Release{}, err
	}

	return latest, settings.WriteValue(ctx, settingKey, string(raw))
}

// load returns the last answer, and false when there is none that can be read.
func load(ctx context.Context) (found, version.Release, bool, error) {
	raw, err := settings.ReadValue(ctx, settingKey)
	if err != nil || raw == "" {
		return found{}, version.Release{}, false, err
	}
	var last found
	if err := json.Unmarshal([]byte(raw), &last); err != nil {
		return found{}, version.Release{}, false, nil
	}
	latest, ok := version.Parse(last.Version)

	return last, latest, ok, nil
}

func fetch(ctx context.Context, url string) (version.Release, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return version.Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Skrin")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return version.Release{}, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return version.Release{}, fmt.Errorf("GitHub answered with status %d", res.StatusCode)
	}
	var releases []struct {
		TagName    string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxAnswer)).Decode(&releases); err != nil {
		return version.Release{}, fmt.Errorf("GitHub's answer can't be read: %w", err)
	}
	var latest version.Release
	known := false
	for _, r := range releases {
		// The Mac app's tags start with mac-, so they don't parse.
		release, ok := version.Parse(r.TagName)
		if !ok || r.Draft || r.Prerelease {
			continue
		}
		if !known || release.NewerThan(latest) {
			latest, known = release, true
		}
	}
	if !known {
		return version.Release{}, errors.New("GitHub lists no release of the server")
	}

	return latest, nil
}
