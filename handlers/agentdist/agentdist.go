// Package agentdist serves the one-line installer scripts and built skrin-agent binaries.
package agentdist

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"go.laravel.com/web"

	"app/services"
)

var allowedTargets = map[string]string{
	"darwin/arm64": "skrin-agent-darwin-arm64",
	"darwin/amd64": "skrin-agent-darwin-amd64",
	"linux/amd64":  "skrin-agent-linux-amd64",
}

func Install(r *web.Request) *web.Response {
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	origin := fmt.Sprintf("%s://%s", scheme, r.Host)

	script := fmt.Sprintf(`#!/bin/sh
set -eu

os="$(uname -s | tr '[:upper:]' '[:lower:]')"
arch="$(uname -m)"
case "$arch" in
    x86_64|amd64) arch="amd64" ;;
    arm64|aarch64) arch="arm64" ;;
    *) echo "Unsupported architecture: $arch" >&2; exit 1 ;;
esac

case "$os/$arch" in
    darwin/arm64|darwin/amd64|linux/amd64) ;;
    *) echo "Unsupported platform: $os/$arch" >&2; exit 1 ;;
esac

dest="${HOME}/.local/bin"
mkdir -p "$dest"
curl -fsSL "%s/downloads/agent/${os}/${arch}" -o "${dest}/skrin-agent"
chmod +x "${dest}/skrin-agent"
echo "Installed skrin-agent to ${dest}/skrin-agent"
echo "Next: ${dest}/skrin-agent pair --server %s --code <CODE>"
`, origin, origin)

	return shellScript(script)
}

// InstallMac serves a script that installs Skrin.app, or replaces the one already there.
// The app has no Apple certificate, so macOS blocks it when a browser downloads it, but not
// when curl does. After this the app updates itself.
func InstallMac(r *web.Request) *web.Response {
	releases := services.From(r).MacReleases
	if releases == "" {
		return web.Abort(http.StatusNotFound)
	}

	return shellScript(fmt.Sprintf(`#!/bin/sh
set -eu

main() {
    if [ "$(uname -s)" != "Darwin" ]; then
        echo "This installs Skrin on a Mac." >&2
        exit 1
    fi
    if [ "$(sw_vers -productVersion | cut -d. -f1)" -lt 13 ]; then
        echo "Skrin needs macOS 13 or newer." >&2
        exit 1
    fi

    work="$(mktemp -d)"
    trap 'rm -rf "$work"' EXIT

    echo "Downloading Skrin..."
    curl -fsSL "%s/Skrin.zip" -o "$work/Skrin.zip"
    ditto -x -k "$work/Skrin.zip" "$work"
    codesign --verify --deep --strict "$work/Skrin.app"

    dest="/Applications"
    if [ ! -w "$dest" ]; then
        dest="$HOME/Applications"
        mkdir -p "$dest"
    fi

    # Quit a running Skrin first, and give its helper time to stop.
    running="/Skrin.app/Contents/MacOS/"
    pkill -f "$running" || true
    tries=0
    while pgrep -f "$running" >/dev/null && [ "$tries" -lt 10 ]; do
        tries=$((tries + 1))
        sleep 1
    done

    rm -rf "$dest/Skrin.app"
    ditto "$work/Skrin.app" "$dest/Skrin.app"
    open "$dest/Skrin.app"
    echo "Skrin is installed. Look for it in the menu bar."
}

main
`, releases))
}

func shellScript(script string) *web.Response {
	res := web.Text(script)
	res.Header.Set("Content-Type", "text/x-shellscript; charset=utf-8")
	res.Header.Set("X-Content-Type-Options", "nosniff")

	return res
}

func Download(r *web.Request) *web.Response {
	key := r.PathValue("os") + "/" + r.PathValue("arch")
	filename, ok := allowedTargets[key]
	if !ok {
		return web.Abort(http.StatusNotFound)
	}

	distDir := os.Getenv("SKRIN_AGENT_DIST")
	if distDir == "" {
		distDir = "dist"
	}
	target := filepath.Join(distDir, filename)
	if _, err := os.Stat(target); err != nil {
		return web.Abort(http.StatusNotFound)
	}

	res := web.Download(target, "skrin-agent")
	res.Header.Set("X-Content-Type-Options", "nosniff")

	return res
}
