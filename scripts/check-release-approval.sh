#!/bin/sh
# The last look before a release is published, in a job that has waited for approval. Needs GH_TOKEN and GH_REPO.
set -eu

tag="${1:?usage: check-release-approval.sh <tag> <commit>}"
commit="${2:?usage: check-release-approval.sh <tag> <commit>}"

# GitHub makes an environment that doesn't exist, without protection. Then nobody would have been asked.
reviewers="$(gh api "repos/$GH_REPO/environments/Release" \
    --jq '[.protection_rules[] | select(.type == "required_reviewers") | .reviewers[]] | length')"
if [ "$reviewers" -lt 1 ]; then
    echo "The Release environment has no required reviewer, so nobody has approved this." >&2
    exit 1
fi

# An older build could be approved by mistake, and GitHub may refuse to make a tag for it.
newest="$(gh api "repos/$GH_REPO/commits/main" --jq .sha)"
if [ "$newest" != "$commit" ]; then
    echo "Something has been merged since this was built. Approve the newest build instead." >&2
    exit 1
fi

# A tag that is there already would be used as it is, whatever it points at.
existing="$(gh api "repos/$GH_REPO/git/matching-refs/tags/$tag" --jq ".[] | select(.ref == \"refs/tags/$tag\") | .ref")"
if [ -n "$existing" ]; then
    echo "There is already a tag $tag." >&2
    exit 1
fi
