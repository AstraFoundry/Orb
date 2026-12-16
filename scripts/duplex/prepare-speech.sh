#!/usr/bin/env bash
# Linux CPU counterpart to scripts/stage-asr-runtime.sh. Never stages a Mac bundle.
set -euo pipefail
umask 077
root="$(cd "$(dirname "$0")/../.." && pwd)"
data="${ORB_BENCH_DATA:-$root/.workspace/duplex}/asrbench"
[[ "$(uname -s)" == Linux ]]
mkdir -p "$data"
read -r repo rev < <(python - "$root/scripts/asr-runtime.json" <<'PY'
import json, sys
pin = json.load(open(sys.argv[1]))["speech"]
print(pin["repository"], pin["revision"])
PY
)
source_dir="$data/source"
if [[ ! -d "$source_dir/.git" ]]; then
    git init -q "$source_dir"
    git -C "$source_dir" fetch --depth 1 "$repo" "$rev"
    git -C "$source_dir" checkout --detach FETCH_HEAD
fi
if [[ "$(git -C "$source_dir" rev-parse HEAD)" != "$rev" || -n "$(git -C "$source_dir" status --porcelain)" ]]; then
    echo "Expected a clean pinned checkout at $source_dir" >&2
    exit 1
fi
git -C "$source_dir" submodule update --init --recursive --depth 1
cmake -S "$source_dir" -B "$data/build" -GNinja -DCMAKE_BUILD_TYPE=Release \
    -DGGML_NATIVE=ON -DGGML_METAL=OFF -DGGML_VULKAN=OFF
cmake --build "$data/build" --target speech-cli --parallel "${JOBS:-4}"
test -x "$data/build/speech"
# The native test independently checks the size and digest against AllCatalogs.
model="$data/model.gguf"
digest=416e10c15b4a3d9002bd337d18fc450233fdf68502b6e10d1379d2789838afd0
if [[ ! -e "$model" ]]; then
    tmp="$(mktemp "$data/weights.XXXXXXXX")"
    trap 'rm -f "$tmp"' EXIT
    curl --fail --location --retry 3 -o "$tmp" \
        https://huggingface.co/sakasegawa/Qwen3-ASR-0.6B-GGUF/resolve/ee78f8709547f39bea3b924a16c72403826cac92/Qwen3-ASR-0.6B-Q8_0.gguf
    echo "$digest  $tmp" | sha256sum --check -
    mv "$tmp" "$model"
fi
echo "$digest  $model" | sha256sum --check -
printf 'export ORB_SPEECH_WORKER=%q ORB_ASR_GGUF=%q\n' "$data/build/speech" "$model"
