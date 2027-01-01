#!/bin/sh
# Prints what a changelog says about one version, for its GitHub release. Fails when it says nothing.
set -eu

changelog="${1:?usage: release-notes.sh <changelog> <version>}"
version="${2:?usage: release-notes.sh <changelog> <version>}"

notes="$(awk -v version="$version" '
    /^## / { found = ($2 == version); next }
    found
' "$changelog")"

if [ -z "$(printf %s "$notes" | tr -d '[:space:]')" ]; then
    echo "$changelog has nothing about $version. Give its Unreleased section that number before you tag." >&2
    exit 1
fi
printf '%s\n' "$notes" | sed '/./,$!d'
