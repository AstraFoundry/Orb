#!/bin/bash
# Stop only the resident process for this data directory. Like the packaged
# updater, use the identity at startup. An update may have replaced the path.
set -euo pipefail
data="${ORB_DATA_DIR:-$HOME/Library/Application Support/Orb}"
record="$data/orbd.json"
lock="$data/orbd.lock"
fail() { printf '%s\n' "$*" >&2; exit 1; }

if [[ ! -f "$record" ]]; then
    if [[ -f "$lock" ]] && /usr/sbin/lsof -nP -t -- "$lock" >/dev/null 2>&1; then
        fail "The daemon has the lock but no discovery record. Try again when startup finishes."
    fi
    echo "orbd is already stopped."
    exit 0
fi
pid=$(/usr/bin/plutil -extract pid raw -o - "$record") || fail "Cannot read the daemon PID."
[[ "$pid" =~ ^[1-9][0-9]*$ && "$pid" != 1 ]] || fail "Invalid daemon PID."
if ! kill -0 "$pid" 2>/dev/null; then
    echo "The recorded daemon is no longer running."
    exit 0
fi
inode=$(/usr/bin/plutil -extract build.ino raw -o - "$record") || fail "Cannot verify the daemon build."
[[ "$inode" =~ ^[1-9][0-9]*$ ]] || fail "Invalid daemon build."
# A stale PID can belong to another program, or to another Orb profile.
[[ -f "$lock" && ! -L "$lock" && ! -L "$record" ]] || fail "Cannot verify the daemon lock."
/usr/sbin/lsof -nP -a -p "$pid" -d txt -Fi | grep -Fx "i$inode" >/dev/null || fail "The daemon executable has changed."
[[ "$(/usr/sbin/lsof -nP -a -p "$pid" -u "$(id -u)" -c '/^orbd$/' -t -- "$lock")" == "$pid" ]] ||
    fail "The recorded process does not own this Orb directory."
kill -TERM "$pid"
for ((i=0; i<100; i++)); do
    if ! kill -0 "$pid" 2>/dev/null; then
        echo "Stopped orbd (PID $pid). An open Orb app or LaunchAgent can start it again."
        exit 0
    fi
    sleep 0.1
done
fail "orbd has not exited after 10 seconds. No forced termination was sent."
