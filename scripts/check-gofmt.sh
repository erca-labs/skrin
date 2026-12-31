#!/bin/sh
# Fails and lists the Go files that gofmt would change.
set -eu

unformatted="$(gofmt -l $(git ls-files '*.go'))"
if [ -n "$unformatted" ]; then
    echo "Run gofmt -w on:" >&2
    echo "$unformatted" >&2
    exit 1
fi
