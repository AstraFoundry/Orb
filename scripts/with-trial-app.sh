#!/bin/bash
# Keep the packaged daemon layout required by the installed driver.
# Local experiment launchers can source this function in a dedicated shell.
orb_stage_trial_app() {
    local repo source_app actual
    repo=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P) || return 1
    source_app="${ORB_TRIAL_SOURCE:-$repo/apps/desktop/build/darwin-arm64/Orb.app}"
    [[ -x "$source_app/Contents/Resources/orbd" ]] || {
        echo "Missing packaged daemon in $source_app. Run make build first." >&2
        return 1
    }
    local base
    base=$(cd "${TMPDIR:-/tmp}" && pwd -P) || return 1
    _orb_trial_dir=$(mktemp -d "$base/orb-trial.XXXXXXXX") || return 1
    readonly _orb_trial_dir
    trap 'rm -rf -- "${_orb_trial_dir:?}"' EXIT
    trap 'exit 129' HUP
    trap 'exit 130' INT
    trap 'exit 143' TERM
    ditto "$source_app" "$_orb_trial_dir/Orb.app" || return 1
    codesign --verify --deep --strict "$_orb_trial_dir/Orb.app" || return 1
    export ORB_TRIAL_DAEMON="$_orb_trial_dir/Orb.app/Contents/Resources/orbd"
    if [[ -n ${ORB_TRIAL_EXPECTED_SHA256:-} ]]; then
        actual=$(shasum -a 256 "$ORB_TRIAL_DAEMON") || return 1
        [[ ${actual%% *} == "$ORB_TRIAL_EXPECTED_SHA256" ]] || {
            echo 'Packaged daemon differs from the requested build.' >&2
            return 1
        }
    fi
}

if [[ ${BASH_SOURCE[0]} == "$0" ]]; then
    set -euo pipefail
    umask 077
    if (( $# == 0 )); then
        echo "Usage: $0 command [args...]" >&2
        exit 2
    fi
    orb_stage_trial_app
    stop_trial() {
        trap '' HUP INT TERM
        kill -TERM "$child" 2>/dev/null || true
        wait "$child" || true
        exit "$1"
    }
    "$@" <&0 &
    child=$!
    trap 'stop_trial 129' HUP
    trap 'stop_trial 130' INT
    trap 'stop_trial 143' TERM
    wait "$child"
fi
