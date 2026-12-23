#!/bin/bash
# Offline lifecycle checks using a real signed build.
set -euo pipefail
cd "$(dirname "$0")/.."
root=$(mktemp -d "${TMPDIR:-/tmp}/orb-lifecycle.XXXXXXXX")
trap 'rm -rf -- "${root:?}"' EXIT
export TMPDIR="$root/temp space" ORB_TRIAL_OUTPUT="$root/evidence"
mkdir "$TMPDIR" "$ORB_TRIAL_OUTPUT"
unset ORB_TRIAL_EXPECTED_SHA256
for result in 0 42 143; do
    status=0
    scripts/with-trial-app.sh bash -ec '
        test -x "$ORB_TRIAL_DAEMON"
        echo "$ORB_TRIAL_DAEMON" > "$ORB_TRIAL_OUTPUT/$1"
        if [[ $1 == 143 ]]; then
            kill -TERM "$PPID"
            exit 0
        fi
        exit "$1"
    ' _ "$result" || status=$?
    test "$status" = "$result"
    test -s "$ORB_TRIAL_OUTPUT/$result"
    test ! -e "$(cat "$ORB_TRIAL_OUTPUT/$result")"
    test -z "$(ls -A "$TMPDIR")"
done
if ORB_TRIAL_EXPECTED_SHA256=invalid scripts/with-trial-app.sh true; then
    exit 1
fi
test -z "$(ls -A "$TMPDIR")"
echo "Trial app lifecycle checks passed."
