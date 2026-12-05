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

# markstack_verify_tag_on_main checks that <tag_or_ref> is reachable from <main_ref> (default: main).
markstack_verify_tag_on_main() {
    local target=${1:-}
    local main_ref=${2:-main}
    [[ -n $target ]] || return 1
    git merge-base --is-ancestor "$target" "$main_ref"
}
