#!/bin/sh
# Boots the landing page's image and checks what it serves.
set -eu

image="${1:?usage: smoke-site.sh <image>}"
name="skrin-site-smoke-$$"

cleanup() {
    docker rm -f "$name" >/dev/null 2>&1 || true
}
trap cleanup EXIT

fail() {
    echo "$image: $1" >&2
    docker logs "$name" >&2 2>&1 || true
    exit 1
}

get() {
    docker exec "$name" wget -q -S -O - "http://127.0.0.1:8080$1" 2>&1
}

docker run -d --name "$name" "$image" >/dev/null

attempt=0
until page="$(get /)"; do
    attempt=$((attempt + 1))
    [ "$attempt" -lt 40 ] || fail "/ did not answer"
    sleep 0.5
done

[ "$(docker exec "$name" id -u)" != 0 ] || fail "the server runs as root"
echo "$page" | grep -q '<h1>' || fail "/ was not prerendered"
echo "$page" | grep -qi 'x-robots-tag: noindex' || fail "/ does not ask search engines to leave it out"
asset="$(echo "$page" | grep -o '/assets/[^"]*\.js' | head -n 1)"
[ -n "$asset" ] || fail "/ loads no script"
get "$asset" | grep -qi 'cache-control:.*immutable' || fail "$asset is missing or not cached"
if get /missing.sh >/dev/null; then
    fail "a missing file is not a 404"
fi

# Documentation pages are prerendered and served under /docs/.
docs_page="$(get /docs/introduction/)" || fail "/docs/introduction/ did not answer"
echo "$docs_page" | grep -q '<h1>Introduction</h1>' || fail "/docs/introduction/ was not prerendered"
echo "$docs_page" | grep -qi 'cache-control: no-cache' || fail "/docs/introduction/ would stay cached"
docs_docker="$(get /docs/setup/docker/)" || fail "/docs/setup/docker/ did not answer"
echo "$docs_docker" | grep -q '<h1>Docker Compose</h1>' || fail "/docs/setup/docker/ was not prerendered"
docs_asset="$(echo "$docs_page" | grep -o '/assets/[^"]*\.js' | head -n 1)"
[ -n "$docs_asset" ] || fail "/docs/introduction/ loads no script"
get "$docs_asset" | grep -qi 'cache-control:.*immutable' || fail "$docs_asset is missing or not cached"


echo "$image serves the landing page."
