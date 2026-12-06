#!/usr/bin/env bash
# Copy or download Orb's voice models into ~/Library/Application Support/Orb/models.
# Files already present are left in place. A copy from this repo's
# .workspace/experiments/voice/models wins over a download.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
dest="${ORB_DATA_DIR:-$HOME/Library/Application Support/Orb}/models"
src="$root/.workspace/experiments/voice/models"
mkdir -p "$dest"

copy_tree() {
	local sentinel="$1"
	local url="$2"
	local top="${sentinel%%/*}"
	if [[ -s "$dest/$sentinel" ]]; then
		echo "ok $sentinel"
		return
	fi
	if [[ -s "$src/$sentinel" ]]; then
		rm -rf "$dest/$top"
		cp -R "$src/$top" "$dest/$top"
		echo "copied $top"
		return
	fi
	local tmp
	tmp="$(mktemp)"
	echo "downloading $top"
	curl -L --fail --retry 3 -o "$tmp" "$url"
	tar -xjf "$tmp" -C "$dest"
	rm -f "$tmp"
	echo "downloaded $top"
}

copy_file() {
	local name="$1"
	local url="$2"
	if [[ -s "$dest/$name" ]]; then
		echo "ok $name"
		return
	fi
	if [[ -s "$src/$name" ]]; then
		cp "$src/$name" "$dest/$name"
		echo "copied $name"
		return
	fi
	echo "downloading $name"
	curl -L --fail --retry 3 -o "$dest/$name" "$url"
}

copy_file "silero_vad.onnx" \
	"https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/silero_vad.onnx"

copy_tree "sherpa-onnx-streaming-paraformer-bilingual-zh-en/encoder.int8.onnx" \
	"https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/sherpa-onnx-streaming-paraformer-bilingual-zh-en.tar.bz2"

copy_tree "kokoro-int8-multi-lang-v1_1/model.int8.onnx" \
	"https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/kokoro-int8-multi-lang-v1_1.tar.bz2"

missing=0
verify() {
	if [[ ! -s "$dest/$1" ]]; then
		echo "missing $dest/$1" >&2
		missing=1
	fi
}

verify "silero_vad.onnx"
verify "sherpa-onnx-streaming-paraformer-bilingual-zh-en/encoder.int8.onnx"
verify "sherpa-onnx-streaming-paraformer-bilingual-zh-en/decoder.int8.onnx"
verify "sherpa-onnx-streaming-paraformer-bilingual-zh-en/tokens.txt"
verify "kokoro-int8-multi-lang-v1_1/model.int8.onnx"
verify "kokoro-int8-multi-lang-v1_1/voices.bin"
verify "kokoro-int8-multi-lang-v1_1/tokens.txt"
verify "kokoro-int8-multi-lang-v1_1/lexicon-us-en.txt"
verify "kokoro-int8-multi-lang-v1_1/lexicon-zh.txt"
verify "kokoro-int8-multi-lang-v1_1/phone-zh.fst"
verify "kokoro-int8-multi-lang-v1_1/date-zh.fst"
verify "kokoro-int8-multi-lang-v1_1/number-zh.fst"
verify "kokoro-int8-multi-lang-v1_1/espeak-ng-data/phontab"

if [[ "$missing" -ne 0 ]]; then
	echo "model setup failed" >&2
	exit 1
fi
echo "models ready in $dest"
