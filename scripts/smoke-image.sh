#!/bin/sh
# Boots the production Skrin image on an empty volume and checks core startup,
# non-root execution, setup over plain HTTP, bundled Syncthing, agent binary,
# HEIC and AVIF thumbnails, a database backup and restore, and a move of the
# database to a separate state folder.
set -eu

image="${1:?usage: smoke-image.sh <image>}"
name="skrin-smoke-$$"
bind_dir=""

cleanup() {
    docker rm -f "$name" "$name-split" "$name-browser" "$name-unwritable" "$name-bind" >/dev/null 2>&1 || true
    docker volume rm "$name" "$name-state" >/dev/null 2>&1 || true
    if [ -n "$bind_dir" ] && [ -d "$bind_dir" ]; then
        docker run --rm -v "$bind_dir:/data" --entrypoint sh "$image" -c 'rm -rf /data/* /data/.[!.]* /data/..?*' >/dev/null 2>&1 || true
        rm -rf "$bind_dir"
    fi
}
trap cleanup EXIT

fail() {
    echo "$image: $1" >&2
    docker logs "$name" >&2 2>&1 || true
    exit 1
}

await() {
    for _ in $(seq 1 60); do
        if "$@" >/dev/null 2>&1; then
            return 0
        fi
        sleep 0.5
    done
    return 1
}

browser() {
    docker exec "$name-browser" curl -sS -o /tmp/page -b /tmp/cookies -c /tmp/cookies \
        -w '%{http_code} %{redirect_url}' "$@"
}

expect() {
    wanted="$1"
    shift
    got="$(browser "$@")" || fail "no answer to $*"
    [ "$got" = "$wanted" ] || fail "expected '$wanted' but got '$got' from $*"
}

xsrf() {
    docker exec "$name-browser" awk '$6 == "XSRF-TOKEN" { print $7 }' /tmp/cookies \
        | sed 's/%3D/=/g; s/%2B/+/g; s/%2F/\//g'
}

# Prints the script in the README's "docker compose run" that starts with $1.
readme_command() {
    sed -n "/^docker compose run --rm skrin sh -c '$1/,/'\$/p" README.md \
        | sed "s/^docker compose run --rm skrin sh -c '//; s/'\$//"
}

docker volume create "$name" >/dev/null
docker run -d --name "$name-browser" --add-host box:127.0.0.1 --entrypoint sleep curlimages/curl:8.17.0 300 >/dev/null
docker run -d --name "$name" --network "container:$name-browser" -v "$name:/data" "$image" >/dev/null

await docker exec "$name" wget -q -O /dev/null http://127.0.0.1:8080/up || fail "/up did not answer"

[ "$(docker exec "$name" id -u)" != 0 ] || fail "skrin runs as root"
[ "$(docker exec "$name" stat -c %a /data/app.key)" = 600 ] || fail "others can read /data/app.key"
docker exec "$name" /usr/bin/syncthing --version >/dev/null || fail "syncthing is missing"
docker exec "$name" ./dist/skrin-agent-linux-amd64 version >/dev/null || fail "skrin-agent does not run"

expect "302 http://box:8080/setup" http://box:8080/
expect "200 " http://box:8080/setup
asset="$(docker exec "$name-browser" grep -o '/build/assets/[^"]*\.js' /tmp/page | head -n 1)"
[ -n "$asset" ] || fail "setup page loads no script"
expect "200 " "http://box:8080$asset"
expect "200 " http://box:8080/favicon.svg
expect "200 " http://box:8080/site.webmanifest
expect "200 " http://box:8080/sw.js
expect "200 " http://box:8080/offline.html
expect "200 " http://box:8080/opening.html
expect "404 " http://box:8080/design
expect "200 " http://box:8080/install-mac

expect "302 http://box:8080/" -H "X-XSRF-TOKEN: $(xsrf)" \
    --data-urlencode "name=Smoke" \
    --data-urlencode "email=smoke@family.local" \
    --data-urlencode "password=a very strong smoke password" \
    http://box:8080/setup
expect "200 " http://box:8080/
expect "200 " http://box:8080/devices
expect "200 " http://box:8080/account

# HEIC and AVIF photos get JPEG thumbnails, decoded inside the image.
for photo in pattern.heic turned.avif; do
    docker exec -i "$name" sh -c "cat > /data/users/1/$photo" < "internal/pictures/testdata/$photo"
    got="$(docker exec "$name-browser" curl -sS -o /tmp/thumb -b /tmp/cookies -w '%{http_code} %{content_type}' \
        "http://box:8080/folders/1/thumb?path=$photo")" || fail "no answer for the thumbnail of $photo"
    [ "$got" = "200 image/jpeg" ] || fail "expected a JPEG thumbnail of $photo but got '$got'"
done

# The image has no list of file types, so a file's contents must not decide that it's a web page.
docker exec "$name" sh -c 'echo "<!DOCTYPE html><script>1</script>" > /data/users/1/page.mov'
got="$(docker exec "$name-browser" curl -sS -o /dev/null -b /tmp/cookies -w '%{http_code} %{content_type}' \
    "http://box:8080/folders/1/preview?path=page.mov")" || fail "no answer for the preview of page.mov"
[ "$got" = "200 application/octet-stream" ] || fail "a web page named .mov is served as '$got'"

# The database is backed up on startup and on demand. Those older than the setup
# above have no owner, so signing in after the restore proves that it's the new one.
await docker exec "$name" test -s /data/.backups/skrin.sqlite || fail "no database backup was made on startup"
docker exec "$name" ./app database:backup >/dev/null || fail "database:backup failed"
[ "$(docker exec "$name" stat -c %a /data/.backups/skrin.sqlite)" = 600 ] || fail "others can read the database backup"
docker exec "$name" sh -c 'ls /data/.backups/skrin-*.sqlite' >/dev/null || fail "the backup from startup wasn't kept"

docker stop "$name" >/dev/null
code="$(docker inspect -f '{{.State.ExitCode}}' "$name")"
[ "$code" = 0 ] || fail "docker stop exited with $code"

# Break the database, and restore it with the command from the README.
docker run --rm -v "$name:/data" "$image" sh -c 'echo broken > /data/skrin.sqlite'
restore="$(readme_command 'cd "\${SKRIN_STATE_DIR')"
[ -n "$restore" ] || fail "found no restore command in the README"
docker run --rm -v "$name:/data" "$image" sh -c "$restore" || fail "the README's restore command failed"
docker start "$name" >/dev/null
await docker exec "$name" wget -q -O /dev/null http://127.0.0.1:8080/up || fail "/up did not answer after the restore"
expect "200 " http://box:8080/admin/people
docker stop "$name" >/dev/null

# With a separate state folder, Skrin refuses to start until the database has
# been moved there with the command from the README. The restore works there too.
docker volume create "$name-state" >/dev/null
docker run --rm --user root -v "$name-state:/state" "$image" chown 10001:10001 /state
split_run() {
    docker run --rm -v "$name:/data" -v "$name-state:/state" -e SKRIN_STATE_DIR=/state "$image" "$@"
}
refused="$(split_run 2>&1)" && fail "started with an empty database next to the existing one"
printf '%s\n' "$refused" | grep -q "there is one in /data/skrin.sqlite" || fail "expected the existing database in the error: $refused"
split_run sh -c '[ -z "$(ls -A /state)" ]' || fail "a refused start left files in /state"
move="$(readme_command 'cd \/data')"
[ -n "$move" ] || fail "found no move command in the README"
split_run sh -c "$move" || fail "the README's move command failed"
docker run -d --name "$name-split" --network "container:$name-browser" -v "$name:/data" -v "$name-state:/state" \
    -e SKRIN_STATE_DIR=/state "$image" >/dev/null
await docker exec "$name-split" wget -q -O /dev/null http://127.0.0.1:8080/up || fail "/up did not answer after the move"
expect "200 " http://box:8080/admin/people
docker exec "$name-split" sh -c '[ ! -e /data/skrin.sqlite ]' || fail "the database is still in /data after the move"
docker stop "$name-split" >/dev/null

split_run sh -c 'echo broken > /state/skrin.sqlite'
split_run sh -c "$restore" || fail "the README's restore command failed with a state folder"
docker start "$name-split" >/dev/null
await docker exec "$name-split" wget -q -O /dev/null http://127.0.0.1:8080/up || fail "/up did not answer after the restore in /state"
expect "200 " http://box:8080/admin/people
docker stop "$name-split" >/dev/null

unwritable_out="$(docker run --name "$name-unwritable" --mount type=tmpfs,destination=/data,tmpfs-mode=0555 "$image" 2>&1)" && fail "expected unwritable /data to fail"
printf '%s\n' "$unwritable_out" | grep -q "10001:10001" || fail "expected 10001:10001 in unwritable /data error: $unwritable_out"
printf '%s\n' "$unwritable_out" | grep -q "chown -R 10001:10001" || fail "expected chown hint in unwritable /data error: $unwritable_out"
docker rm -f "$name-unwritable" >/dev/null 2>&1 || true

case "${DOCKER_HOST:-}" in
    ""|unix://*)
        bind_dir="$(mktemp -d)"
        chmod 0777 "$bind_dir"
        docker run -d --name "$name-bind" -v "$bind_dir:/data" "$image" >/dev/null
        await docker exec "$name-bind" wget -q -O /dev/null http://127.0.0.1:8080/up || fail "bind-mounted /data did not answer /up"
        [ -f "$bind_dir/app.key" ] || fail "bind-mounted /data did not create app.key"
        docker stop "$name-bind" >/dev/null
        docker rm -f "$name-bind" >/dev/null 2>&1 || true
        ;;
esac

echo "$image booted cleanly as non-root with Syncthing, skrin-agent, setup, /devices, photo thumbnails, and a database restore verified."
