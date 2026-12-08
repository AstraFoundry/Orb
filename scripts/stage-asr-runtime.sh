#!/usr/bin/env bash
# Stage the pinned speech.cpp worker for darwin-arm64 with Metal.
#
# This clones speech.cpp and its ggml submodule, so it needs a network
# connection, CMake, and the macOS 14 SDK. Command Line Tools are enough.
# It does not download the Qwen3-ASR weights (about 2.18 GB); onboarding
# installs those, or Orb reuses a verified copy from Arion.
#
# Output: apps/desktop/resources/darwin-arm64/asr/speech
# mygo copies resources/darwin-arm64 into Orb.app/Contents/Resources the
# same way it copies orbd, so the worker lands at Contents/Resources/asr/speech.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
pins="$root/scripts/asr-runtime.json"
platform="darwin-arm64"

eval "$(python3 - "$pins" "$platform" <<'PY'
import json, shlex, sys
pins = json.load(open(sys.argv[1]))
platform = sys.argv[2]
speech = pins["speech"]
cfg = pins["platforms"][platform]
if not cfg.get("metal"):
    raise SystemExit("darwin-arm64 must build with Metal")
def emit(name, value):
    print(f"{name}={shlex.quote(str(value))}")
emit("SPEECH_VERSION", speech["version"])
emit("SPEECH_REPO", speech["repository"])
emit("SPEECH_REV", speech["revision"])
emit("SPEECH_ARCH", cfg["architecture"])
emit("SPEECH_MIN", cfg["minimumMacOS"])
PY
)"

work="$root/.workspace/native-asr"
source="$work/speech.cpp"
build="$work/speech-$platform"
dest="$root/apps/desktop/resources/$platform/asr"
mkdir -p "$work"

if [[ ! -d "$source/.git" ]]; then
	git clone --no-checkout "$SPEECH_REPO" "$source"
fi
git -C "$source" checkout --detach "$SPEECH_REV"
git -C "$source" submodule update --init --recursive
if [[ -n "$(git -C "$source" status --porcelain --untracked-files=no)" ]]; then
	echo "Pinned speech.cpp source or submodule has local modifications" >&2
	exit 1
fi

cmake -S "$source" -B "$build" \
	-DCMAKE_BUILD_TYPE=Release \
	-DGGML_NATIVE=OFF \
	-DGGML_METAL=ON \
	-DGGML_METAL_EMBED_LIBRARY=ON \
	-DGGML_VULKAN=OFF \
	-DGGML_AVX2=OFF \
	-DGGML_FMA=OFF \
	-DGGML_F16C=OFF \
	-DCMAKE_OSX_ARCHITECTURES="$SPEECH_ARCH" \
	-DCMAKE_OSX_DEPLOYMENT_TARGET="$SPEECH_MIN"

jobs="$(sysctl -n hw.ncpu)"
cmake --build "$build" --config Release --target speech-cli --parallel "$jobs"

binary="$build/speech"
if [[ ! -x "$binary" ]]; then
	echo "speech.cpp build did not produce speech" >&2
	exit 1
fi

rm -rf "$dest"
mkdir -p "$dest/licenses"
cp "$binary" "$dest/speech"
chmod 755 "$dest/speech"

copy_license() {
	local name="$1"
	local dir="$2"
	if [[ ! -f "$dir/LICENSE" ]]; then
		echo "Missing license: $dir/LICENSE" >&2
		exit 1
	fi
	mkdir -p "$dest/licenses/$name"
	cp "$dir/LICENSE" "$dest/licenses/$name/LICENSE"
}
copy_license speech.cpp "$source"
copy_license ggml "$source/ggml"
if [[ -d "$source/vendor" ]]; then
	for dir in "$source/vendor"/*; do
		[[ -d "$dir" ]] || continue
		copy_license "$(basename "$dir")" "$dir"
	done
fi

python3 - "$dest/runtime.json" "$platform" "$SPEECH_VERSION" "$SPEECH_REPO" "$SPEECH_REV" "$SPEECH_ARCH" "$SPEECH_MIN" <<'PY'
import json, sys
path, platform, version, repo, rev, arch, minimum = sys.argv[1:]
doc = {
    "platform": platform,
    "configuration": {
        "architecture": arch,
        "minimumMacOS": minimum,
        "metal": True,
        "metalEmbedded": True,
    },
    "speech": {"version": version, "repository": repo, "revision": rev},
}
open(path, "w").write(json.dumps(doc, indent=2) + "\n")
PY

echo "Staged native ASR for $platform at $dest/speech (speech.cpp $SPEECH_VERSION)."
