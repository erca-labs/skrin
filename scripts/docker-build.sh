#!/bin/sh
# Builds a production image on a BuildKit daemon backed by /ci-cache when available: Skrin's, or
# the one DOCKERFILE names.
set -eu

tag="${1:?usage: docker-build.sh <image-tag> [version]}"
version="${2:-development}"
state="${BUILDKIT_STATE:-/ci-cache/buildkit/skrin}"
daemon="skrin-buildkitd-$$"
builder="skrin-ci-$$"
lock_dir="/ci-cache/locks"
lock_timeout="${BUILDKIT_LOCK_TIMEOUT:-600}"

if [ -d "$lock_dir" ] && [ -w "$lock_dir" ] && command -v flock >/dev/null 2>&1; then
    lock_name="$(printf '%s' "$state" | tr -c 'A-Za-z0-9._-' '_')"
    lock_file="$lock_dir/${lock_name}.lock"
    exec 9>"$lock_file"
    if ! flock -n 9; then
        echo "Waiting up to ${lock_timeout}s for BuildKit lock on $state..." >&2
        flock -w "$lock_timeout" 9
    fi
fi

cleanup() {
    docker buildx rm --force "$builder" >/dev/null 2>&1 || true
    docker rm --force "$daemon" >/dev/null 2>&1 || true
}
trap 'exit 143' TERM
trap 'exit 130' INT
trap cleanup EXIT

dump_daemon_logs() {
    echo "--- $daemon logs ---" >&2
    docker logs --tail 100 "$daemon" >&2 || true
    echo "--- end $daemon logs ---" >&2
}

docker create --name "$daemon" --privileged \
    --volume "$state:/var/lib/buildkit" \
    moby/buildkit:v0.23.2 --oci-worker-gc=false >/dev/null
docker start "$daemon" >/dev/null

attempt=0
until docker exec "$daemon" buildctl debug workers >/dev/null 2>&1; do
    if [ "$(docker inspect -f '{{.State.Running}}' "$daemon" 2>/dev/null || echo false)" != "true" ]; then
        echo "BuildKit daemon $daemon exited before becoming ready." >&2
        dump_daemon_logs
        exit 1
    fi
    attempt=$((attempt + 1))
    if [ "$attempt" -ge 30 ]; then
        echo "Timed out waiting for BuildKit daemon $daemon to become ready." >&2
        dump_daemon_logs
        exit 1
    fi
    sleep 1
done

docker buildx create --name "$builder" --driver remote "docker-container://$daemon" >/dev/null
if ! docker buildx build --builder "$builder" --load --file "${DOCKERFILE:-Dockerfile}" --build-arg "VERSION=$version" --tag "$tag" .; then
    dump_daemon_logs
    exit 1
fi

docker exec "$daemon" buildctl prune --all --keep-storage 6000 >/dev/null || true
