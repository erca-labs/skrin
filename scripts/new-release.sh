#!/bin/sh
# Looks up the newest version in a changelog, and whether it has been released. Its output is for $GITHUB_OUTPUT.
set -eu

changelog="${1:?usage: new-release.sh <changelog> <tag prefix>}"
prefix="${2:?usage: new-release.sh <changelog> <tag prefix>}"

version="$(awk '/^## / && $2 != "Unreleased" { print $2; exit }' "$changelog")"
if ! printf '%s\n' "$version" | grep -Eqx '(0|[1-9][0-9]*)(\.(0|[1-9][0-9]*)){2}'; then
    echo "The newest version in $changelog can't be used: '$version'. Write it like this: ## 1.2.3 (2027-01-31)" >&2
    exit 1
fi

tag="$prefix$version"
# 2 means that there is no such tag. Anything else is an error, and not a reason to release.
status=0
git ls-remote --exit-code --tags origin "refs/tags/$tag" >/dev/null || status=$?
case "$status" in
    0) new=false ;;
    2) new=true ;;
    *) exit "$status" ;;
esac

if [ "$new" = true ]; then
    "$(dirname "$0")/release-notes.sh" "$changelog" "$version" >/dev/null
fi
printf 'version=%s\ntag=%s\nnew=%s\n' "$version" "$tag" "$new"
