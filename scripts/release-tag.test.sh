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
