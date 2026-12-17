#!/bin/bash
# Exercise the real executable, including a stale record and a moved binary.
set -euo pipefail
root="$(mktemp -d "${TMPDIR:-/tmp}/orb-stop.XXXXXXXX")"
pid=""
cleanup() {
    if [[ -n "$pid" ]]; then
        kill -TERM "$pid" 2>/dev/null || true
        wait "$pid" || true
    fi
    rm -rf "$root"
}
trap cleanup EXIT
export ORB_DATA_DIR="$root/test profile"
mkdir -p "$ORB_DATA_DIR" "$root/other"
(cd apps/orbd && go build -o "$root/orbd" .)
"$root/orbd" >"$root/log" 2>&1 &
pid=$!
for ((i=0; i<200; i++)); do
    if [[ -s "$ORB_DATA_DIR/orbd.json" ]]; then break; fi
    kill -0 "$pid"
    sleep .1
done
test -s "$ORB_DATA_DIR/orbd.json"
test "$(/usr/bin/plutil -extract pid raw -o - "$ORB_DATA_DIR/orbd.json")" = "$pid"
touch "$ORB_DATA_DIR/keep"
# A stale PID and build in another profile cannot stop the real owner.
inode=$(/usr/bin/plutil -extract build.ino raw -o - "$ORB_DATA_DIR/orbd.json")
printf '{"pid":%s,"build":{"ino":%s}}\n' "$pid" "$inode" > "$root/other/orbd.json"
touch "$root/other/orbd.lock"
if ORB_DATA_DIR="$root/other" make stop-orbd > "$root/mismatch" 2>&1; then
    echo "Wrong profile was accepted" >&2
    exit 1
fi
kill -0 "$pid"
mv "$root/orbd" "$root/loaded"
make stop-orbd
wait "$pid"
pid=""
test -f "$ORB_DATA_DIR/keep"
test -f "$ORB_DATA_DIR/orb.db"
test ! -f "$ORB_DATA_DIR/orbd.json"
make stop-orbd
echo "Cross-profile refusal, shutdown, data retention and repeat stop passed."
