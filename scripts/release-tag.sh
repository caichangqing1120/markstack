#!/usr/bin/env bash

markstack_parse_release_tag() {
    local tag=${1:-}
    case "$tag" in
        beta-v*) MARKSTACK_RELEASE_CHANNEL=beta; MARKSTACK_RELEASE_VERSION=${tag#beta-v} ;;
        v*) MARKSTACK_RELEASE_CHANNEL=stable; MARKSTACK_RELEASE_VERSION=${tag#v} ;;
        *) return 1 ;;
    esac
    [[ $MARKSTACK_RELEASE_VERSION =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]
}
