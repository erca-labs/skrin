#!/bin/sh
# Builds the stdlib-only Skrin Mac/Linux agent binaries into dist/.
set -eu

version="${1:-dev}"
mkdir -p dist

for target in "darwin arm64" "darwin amd64" "linux amd64"; do
    set -- $target
    GOOS="$1" GOARCH="$2" CGO_ENABLED=0 \
        go build -trimpath -ldflags="-s -w -X main.Version=$version" \
        -o "dist/skrin-agent-$1-$2" ./cmd/agent
done
