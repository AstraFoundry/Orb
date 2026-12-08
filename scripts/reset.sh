#!/usr/bin/env bash
# Reset Orb on this Mac, at one of these levels (each includes nothing above it
# unless it says so):
#
#   config   Settings, first-run onboarding, agent choices, model profiles,
#            window positions and answered setup offers. Conversations, goals,
#            the Feed, memory, plugins and models stay. Orb starts at
#            onboarding again. (make reset)
#   data     Everything Orb keeps in its data folder except the speech models:
#            config plus conversations, goals, the Feed, memory, triggers,
#            skills, connectors and logs. (make reset-data)
#   models   Orb's own downloaded speech models only. Arion's models are never
#            touched; Orb reuses or downloads them again at onboarding.
#            (make reset-models)
#   secrets  Orb's Keychain items: API keys and connector secrets.
#            (make reset-secrets)
#   all      data + models + secrets: Orb as if never run. (make reset-all)
#
# Orb's app and daemon are stopped first. Every level but config asks for
# confirmation; YES=1 skips it. ORB_DATA_DIR resets another data folder.
set -euo pipefail

level="${1:-config}"
data="${ORB_DATA_DIR:-$HOME/Library/Application Support/Orb}"
dev_state="$HOME/Library/Application Support/Orb Dev"
service="si.astrafoundry.orb"

case "$level" in
config | data | models | secrets | all) ;;
*)
	echo "usage: $0 [config|data|models|secrets|all]" >&2
	exit 2
	;;
esac

confirm() {
	if [[ "${YES:-}" == "1" ]]; then
		return
	fi
	printf '%s\nType "reset" to go on: ' "$1"
	if ! read -r answer; then
		answer=""
	fi
	if [[ "$answer" != "reset" ]]; then
		echo "Nothing was reset."
		exit 1
	fi
}

case "$level" in
data) confirm "This deletes Orb's conversations, goals, Feed, memory, plugins and settings in $data (speech models stay)." ;;
models) confirm "This deletes Orb's downloaded speech models in $data/models (Arion's stay)." ;;
secrets) confirm "This deletes Orb's API keys and connector secrets from the Keychain ($service)." ;;
all) confirm "This deletes everything Orb keeps: $data, its speech models and its Keychain items." ;;
esac

# Stop the app first, or it starts the daemon again.
stop_orb() {
	# The app has no data folder of its own to match: stop it only when
	# resetting the default folder it uses.
	if [[ -z "${ORB_DATA_DIR:-}" ]]; then
		pkill -f "/Orb( Dev)?\.app/Contents/MacOS/Orb( Dev)?$" 2>/dev/null || true
	fi
	local pid=""
	if [[ -f "$data/orbd.json" ]]; then
		pid="$(sed -n 's/.*"pid":\([0-9]*\).*/\1/p' "$data/orbd.json")"
	fi
	if [[ -n "$pid" ]] && kill -0 "$pid" 2>/dev/null; then
		kill "$pid" 2>/dev/null || true
	fi
	pkill -f "orbd -data-dir $data" 2>/dev/null || true
	for _ in $(seq 1 20); do
		if ! pgrep -f "orbd -data-dir $data" >/dev/null 2>&1; then
			break
		fi
		sleep 0.25
	done
	rm -f "$data/orbd.json" "$data/orbd.lock"
}

reset_config() {
	local db="$data/orb.db"
	if [[ -f "$db" ]]; then
		sqlite3 "$db" "DELETE FROM settings; DELETE FROM meta WHERE key = 'onboarded'; DELETE FROM agent_prefs;"
	fi
	rm -f "$data/models.json" "$data/inherit.json" "$data/proactive.json" "$data/window-state.json" "$dev_state/window-state.json"
	echo "Reset Orb's settings and onboarding. Conversations, goals, memory, plugins and models are kept."
}

reset_data() {
	if [[ -d "$data" ]]; then
		find "$data" -mindepth 1 -maxdepth 1 ! -name models -exec rm -rf {} +
	fi
	rm -f "$dev_state/window-state.json"
	echo "Reset Orb's data in $data. Speech models are kept."
}

reset_models() {
	rm -rf "$data/models"
	echo "Removed Orb's speech models. Arion's are untouched."
}

reset_secrets() {
	local n=0
	while security delete-generic-password -s "$service" >/dev/null 2>&1; do
		n=$((n + 1))
	done
	echo "Removed $n Keychain item(s) of $service."
}

stop_orb
case "$level" in
config) reset_config ;;
data) reset_data ;;
models) reset_models ;;
secrets) reset_secrets ;;
all)
	reset_data
	reset_models
	reset_secrets
	rm -rf "$data" "$dev_state"
	;;
esac
