#!/usr/bin/env bash
# Run a delegated agent task: run.sh <name> <prompt-file> [cursor|codex]
# Tries the preferred engine first and falls back to the other on quota errors.
set -uo pipefail
name="$1"; prompt_file="$2"; engine="${3:-cursor}"
root="$(cd "$(dirname "$0")/../.." && pwd)"
log="$root/.workspace/logs/$name.log"
mkdir -p "$root/.workspace/logs"
prompt="$(cat "$prompt_file")"
run_cursor() { cursor-agent -p --model "${CURSOR_MODEL:-grok-4.7-high}" --force --trust --approve-mcps --output-format text "$prompt"; }
run_codex() { codex exec -m gpt-6.2-sol -c 'model_reasoning_effort="high"' -s danger-full-access --skip-git-repo-check "$prompt" < /dev/null; }
attempt() {
  echo "=== [$name] engine=$1 start $(date '+%F %T')" >>"$log"
  if [ "$1" = cursor ]; then run_cursor >>"$log" 2>&1; else run_codex >>"$log" 2>&1; fi
  local code=$?
  echo "=== [$name] engine=$1 exit=$code $(date '+%F %T')" >>"$log"
  return $code
}
cd "$root"
# Retry quick failures (network blips, an empty model list) before falling back.
for try in 1 2 3; do
  started=$(date +%s)
  attempt "$engine"
  code=$?
  [ $code -eq 0 ] && break
  [ $(( $(date +%s) - started )) -gt 120 ] && break
  echo "=== [$name] quick failure, retrying in 30s" >>"$log"
  sleep 30
done
if [ $code -ne 0 ]; then
  other=cursor; [ "$engine" = cursor ] && other=codex
  echo "=== [$name] falling back to $other" >>"$log"
  attempt "$other"
fi
