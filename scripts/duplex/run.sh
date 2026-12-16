#!/usr/bin/env bash
# Run from a trusted Orb checkout. All live suites use paid DeepSeek speech by default.
set -euo pipefail
umask 077
root="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$root"
export ORB_BENCH="$root/scripts/duplex"
export ORB_BENCH_VOICE="${ORB_BENCH_VOICE:-deepseek}"
if [[ "${1:-}" == transfer ]]; then
    export ORB_BROWSER_VIEW=pixels
    : "${ORB_FLOW_SEED:=$(python -c 'import secrets; print(secrets.randbelow(10**9))')}"
    echo "Transfer seed $ORB_FLOW_SEED" >&2
fi
flow_seed="${ORB_FLOW_SEED:-42}"
if [[ "$flow_seed" != 42 && ( ( "${1:-}" != flows && "${1:-}" != transfer ) || ! "$flow_seed" =~ ^(0|[1-9][0-9]{0,8})$ ) ]]; then
    echo 'ORB_FLOW_SEED requires flows or transfer and a nonnegative integer of up to nine digits.' >&2
    exit 2
fi
case "$ORB_BENCH_VOICE" in
    deepseek|legacy) ;;
    *) echo "Unknown ORB_BENCH_VOICE" >&2; exit 2 ;;
esac
data="${ORB_BENCH_DATA:-$root/.workspace/duplex}"
export ORB_RESULTS="${ORB_RESULTS:-$data/results}"
export ORB_MODELS_DIR="${ORB_MODELS_DIR:-$data/models}"
export ORB_MINIWOB="${ORB_MINIWOB:-$data/mini/miniwob/html/miniwob}"
export ORB_ZIPFORMER="${ORB_ZIPFORMER:-$data/sherpa-onnx-streaming-zipformer-en-2023-06-26}"
bilingual="sherpa-onnx-x-asr-160ms-streaming-zipformer-transducer-zh-en-int8-2026-06-05"
export OPENBLAS_NUM_THREADS=1 OMP_NUM_THREADS=1
mkdir -p "$data" "$ORB_RESULTS"
export PYTHONPATH="$data/python${PYTHONPATH:+:$PYTHONPATH}"
fetch_asr() {
    local name="$1" digest="$2" archive="$data/$1.tar.bz2"
    if [[ ! -s "$archive" ]]; then
        curl --fail --location --retry 3 "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/$name.tar.bz2" -o "$archive"
    fi
    echo "$digest  $archive" | sha256sum --check -
    if [[ ! -f "$data/$name/tokens.txt" ]]; then tar -xjf "$archive" -C "$data"; fi
}
prepare() {
    local revision=63ef788082fc5f51bd8f134ff8135831f6621457
    if [[ ! -d "$data/mini/.git" ]]; then
        git init -q "$data/mini"
        git -C "$data/mini" fetch -q --depth=1 https://github.com/Farama-Foundation/miniwob-plusplus.git "$revision"
        git -C "$data/mini" checkout -q --detach FETCH_HEAD
    fi
    [[ "$(git -C "$data/mini" rev-parse HEAD)" == "$revision" ]]
    python -m pip install --target "$data/python" sherpa-onnx==2.0.4 numpy==2.5.5 playwright==1.62.0
    if [[ "$ORB_BENCH_VOICE" == deepseek ]]; then
        mkdir -p "$ORB_MODELS_DIR"
        local vad="$ORB_MODELS_DIR/silero_vad.onnx"
        if [[ ! -s "$vad" ]]; then
            curl --fail --location --retry 3 "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/silero_vad.onnx" -o "$vad"
        fi
        echo "9e2449e1087496d8d4caba907f23e0bd3f78d91fa552479bb9c23ac09cbb1fd6  $vad" | sha256sum --check -
        return
    fi
    ORB_DATA_DIR="$data" bash scripts/models.sh
    fetch_asr sherpa-onnx-streaming-zipformer-en-2023-06-26 639e25b578e9e997131402199419c13a941f8e4e198e2da1ce57dbf5cf401282
    fetch_asr "$bilingual" bdf2c0f2474d34bf479871b0f298c74a6f6bf15f24a492dc5401aa3041811915
}
case "${1:-}" in
    prepare) prepare; exit ;;
    report) exec python "$ORB_BENCH/report.py" "$ORB_RESULTS" ;;
    native|overlap|browser|flows|transfer|games|readback|all) ;;
    *) echo 'Usage: run.sh {prepare|native|all|browser|flows|transfer|games|overlap|readback|report}' >&2; exit 2 ;;
esac
go test -c -tags 'orbbench orbqta' -o "$data/duplex.test" ./apps/orbd/internal/runtime
key=""
request_key() {
    if [[ -z "$key" ]]; then
        read -r -s -p "DeepSeek test key: " key
        echo >&2
        [[ -n "$key" ]]
    fi
}
if [[ "$1" == readback ]]; then
    if [[ "$ORB_BENCH_VOICE" == deepseek ]]; then
        request_key
        printf '%s\n' "$key" | "$data/duplex.test" -test.run '^TestDeepSeekVoiceReadback$' -test.v -test.timeout 5m
        exit
    fi
    : "${ORB_ASR_GGUF:?provide Orb ASR weights}" "${ORB_SPEECH_WORKER:?provide the speech.cpp worker}"
    exec "$data/duplex.test" -test.run '^TestLocalVoiceReadback$' -test.v -test.timeout 5m
fi
if [[ "$1" == native ]]; then
    if [[ ! "${DISPLAY:-}" =~ ^:[0-9]+$ || "${ORB_TEST_DISPLAY:-}" != "$DISPLAY" ]]; then
        echo 'Select an isolated X11 display with ORB_TEST_DISPLAY and DISPLAY.' >&2
        exit 2
    fi
    request_key
    export ORB_SPEECH="${ORB_SPEECH:-1}"
    exec "$data/duplex.test" -test.run '^TestNativeDesktop$' -test.v -test.timeout 45m < <(printf '%s\n' "$key"; cat)
fi
if [[ "$1" == games ]]; then
    export ORB_GAMES="${ORB_GAMES:-2048 tic 2048-up 2048-stop tic-edge tic-defend tic-defend}"
    request_key
    printf '%s\n' "$key" | "$data/duplex.test" -test.run '^TestLiveGames$' -test.v -test.timeout 20m
    exit
fi
if [[ "$1" == transfer ]]; then
    test -x "${CHROMIUM:-/usr/bin/chromium}"
    [[ ! -e "$ORB_RESULTS/all.jsonl" && "$ORB_BENCH_VOICE" == deepseek ]]
    [[ $(find "$ORB_MINIWOB" -maxdepth 1 -name '*.html' | wc -l) -eq 130 ]]
    request_key
    printf '%s\nall %s overlap all\n' "$key" "$flow_seed" | "$data/duplex.test" -test.run '^TestLinuxDuplexBenchmark$' -test.timeout 70m
    unset key
    exec python "$ORB_BENCH/score_transfer.py" "$ORB_RESULTS"
fi
if [[ "$1" != browser && "$1" != flows ]]; then
    if [[ "$ORB_BENCH_VOICE" == deepseek ]]; then request_key; fi
    printf '%s\n' "$key" | ORB_ZIPFORMER="${ORB_BILINGUAL:-$data/$bilingual}" "$data/duplex.test" -test.run '^TestLinuxOverlap$' -test.timeout 8m
fi
if [[ "$1" != overlap ]]; then
    test -x "${CHROMIUM:-/usr/bin/chromium}"
    mapfile -t serial < "$ORB_BENCH/serial.txt"
    mapfile -t flows < "$ORB_BENCH/workflows.txt"
    mapfile -t tasks < <(find "$ORB_MINIWOB" -maxdepth 1 -name '*.html' -printf '%f\n' | LC_ALL=C sort | sed 's/\.html$//')
    [[ ${#tasks[@]} == 130 && ${#flows[@]} == 39 && ${#serial[@]} == 8 ]]
    if compgen -G "$ORB_RESULTS/s42-*.jsonl" >/dev/null || compgen -G "$ORB_RESULTS/flow-*.jsonl" >/dev/null || compgen -G "$ORB_RESULTS/serial-*.jsonl" >/dev/null; then
        echo "Use an empty ORB_RESULTS directory." >&2
        exit 1
    fi
    request_key
    {
        printf '%s\n' "$key"
        if [[ "$1" != flows ]]; then
            for ((i=0;i<130;i+=13)); do
                printf 's42-%02d 42 %s\n' "$((1+i/13))" "${tasks[*]:i:13}"
            done
        fi
        for ((i=0;i<39;i+=13)); do
            printf 'flow-%02d %s overlap %s\n' "$((1+i/13))" "$flow_seed" "${flows[*]:i:13}"
        done
        if [[ "$1" != flows ]]; then
            # Each batch must finish before the next one starts.
            for i in "${!serial[@]}"; do
                printf 'serial-%d 42 overlap %s\n' "$i" "${serial[i]}"
            done
        fi
    } | "$data/duplex.test" -test.run '^TestLinuxDuplexBenchmark$' -test.timeout 70m
    unset key
fi
if [[ "$1" == all ]]; then python "$ORB_BENCH/report.py" "$ORB_RESULTS"; fi
