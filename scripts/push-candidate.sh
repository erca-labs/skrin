#!/bin/sh
# Pushes an image that was built and tested as "candidate", and prints its digest for $GITHUB_OUTPUT.
set -eu

image="${1:?usage: push-candidate.sh <image>}"

docker push "$image:candidate" >&2
digest="$(docker inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$image:candidate" | sed -n "s|^$image@||p" | head -n 1)"
case "$digest" in
    sha256:*) printf 'digest=%s\n' "$digest" ;;
    *)
        echo "Found no digest for $image:candidate." >&2
        exit 1
        ;;
esac
