#!/usr/bin/env bash
set -euo pipefail

source "$(dirname -- "$0")/release-tag.sh"
for tag in v0.1.0 beta-v0.1.0 beta-v1.12.3; do
    markstack_parse_release_tag "$tag"
    [[ $MARKSTACK_RELEASE_VERSION == "${tag##*v}" ]]
    if [[ $tag == beta-* ]]; then
        [[ $MARKSTACK_RELEASE_CHANNEL == beta ]]
    else
        [[ $MARKSTACK_RELEASE_CHANNEL == stable ]]
    fi
done
for tag in '' beta beta-v0.1 beta-v0.1.0-rc.1 beta-v01.2.3 v1.02.3 v1.2.3-beta.1; do
    if markstack_parse_release_tag "$tag"; then
        printf 'accepted invalid release tag: %s\n' "$tag" >&2
        exit 1
    fi
done

# Verify main-ancestry guard on an isolated temporary git repository.
tmp_repo=$(mktemp -d)
trap 'rm -rf "$tmp_repo"' EXIT
(
    cd "$tmp_repo"
    git init -q -b main
    git config user.name test
    git config user.email test@example.com
    printf 'a\n' > a.txt
    git add a.txt && git commit -q -m init
    git tag v1.0.0
    if ! markstack_verify_tag_on_main v1.0.0 main; then
        printf 'expected v1.0.0 on main to pass ancestry check\n' >&2
        exit 1
    fi
    git checkout -q -b side
    printf 'b\n' > b.txt
    git add b.txt && git commit -q -m side
    git tag v1.1.0-side
    if markstack_verify_tag_on_main v1.1.0-side main; then
        printf 'expected off-main tag v1.1.0-side to fail ancestry check\n' >&2
        exit 1
    fi
)
