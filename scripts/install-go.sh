#!/bin/sh
# Installs the Go release that go.mod asks for. Goes away once the runner image has Go.
set -eu

minor="go$(awk '/^go /{print $2}' go.mod)"
# include=all: the default list holds only the newest patch of each supported release,
# so a pinned patch like 1.27.4 drops out of it the day 1.27.5 ships. Newest first.
version="$(curl -fsSL 'https://go.dev/dl/?mode=json&include=all' | python3 -c "import json, sys; print(next(r['version'] for r in json.load(sys.stdin) if r['version'] == sys.argv[1] or r['version'].startswith(sys.argv[1] + '.')))" "$minor")"
curl -fsSL "https://go.dev/dl/${version}.linux-$(dpkg --print-architecture).tar.gz" | tar -C /usr/local -xz
