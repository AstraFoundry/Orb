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
run_codex() { codex exec -m gpt-6.2-sol -c 'model_reasoning_effort="high"' -s danger-full-access --skip-git-repo-check "$prompt"; }
attempt() {
  echo "=== [$name] engine=$1 start $(date '+%F %T')" >>"$log"
  if [ "$1" = cursor ]; then run_cursor >>"$log" 2>&1; else run_codex >>"$log" 2>&1; fi
  local code=$?
  echo "=== [$name] engine=$1 exit=$code $(date '+%F %T')" >>"$log"
  return $code
}
cd "$root"
attempt "$engine"
code=$?
if [ $code -ne 0 ] || tail -20 "$log" | grep -qiE "usage limit|rate limit|quota|out of credits|insufficient"; then
  other=cursor; [ "$engine" = cursor ] && other=codex
  echo "=== [$name] falling back to $other" >>"$log"
  attempt "$other"
fi
