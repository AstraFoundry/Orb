"""Linux CPU audio adapter. JSON lines on stdio, PCM16LE in base64."""

import base64
import json
import os
import sys
from pathlib import Path

import numpy as np
import sherpa_onnx as so

models = Path(os.environ["ORB_MODELS_DIR"])
mode = sys.argv[1]


def unpack(data):
    return np.frombuffer(base64.b64decode(data), dtype="<i2").astype(np.float32) / 32768


def pack(samples):
    return base64.b64encode(
        (np.clip(samples, -1, 0.99996) * 32768).astype("<i2")
    ).decode()


if mode == "speak":
    root = models / "kokoro-int8-multi-lang-v1_1"
    cfg = so.OfflineTtsConfig()
    k = cfg.model.kokoro
    k.model, k.voices, k.tokens = [
        str(root / f) for f in ("model.int8.onnx", "voices.bin", "tokens.txt")
    ]
    k.data_dir = str(root / "espeak-ng-data")
    k.lexicon = ",".join(
        str(root / ("lexicon-" + lang + ".txt")) for lang in ["us-en", "zh"]
    )
    cfg.model.num_threads = 1
    cfg.max_num_sentences = 1
    synth = so.OfflineTts(cfg)

    def run(msg):
        audio = synth.generate(msg["text"], sid=msg.get("speaker", 0), speed=1.0)
        assert audio.sample_rate == 24000
        return {"audio": pack(audio.samples)}

elif mode in ("hear", "vad"):
    if mode == "hear":
        folder = Path(os.environ["ORB_ZIPFORMER"])

        def model(kind):
            return str(
                next(folder.glob(kind + "*.int8.onnx"), folder / (kind + ".onnx"))
            )

        stt = so.OnlineRecognizer.from_transducer(
            tokens=str(folder / "tokens.txt"),
            encoder=model("encoder"),
            decoder=model("decoder"),
            joiner=model("joiner"),
            num_threads=1,
            decoding_method=os.environ.get("ORB_ASR_DECODING", "greedy_search"),
        )

    cfg = so.VadModelConfig()
    cfg.silero_vad.model = str(models / "silero_vad.onnx")
    cfg.silero_vad.threshold = 0.5
    cfg.silero_vad.min_silence_duration = 0.03
    cfg.silero_vad.min_speech_duration = 0.03
    cfg.silero_vad.window_size = 512
    cfg.sample_rate = 16000
    vad = so.VoiceActivityDetector(cfg, buffer_size_in_seconds=30)

    def run(msg):
        global stream
        if msg.get("reset"):
            vad.reset()
            if mode == "hear":
                stream = stt.create_stream()
            return {}
        pcm = unpack(msg["audio"])
        vad.accept_waveform(pcm)
        if mode == "vad":
            while not vad.empty():
                vad.pop()
            return {"speech": vad.is_speech_detected()}
        stream.accept_waveform(16000, pcm)
        while stt.is_ready(stream):
            stt.decode_stream(stream)
        return {
            "speech": vad.is_speech_detected(),
            "text": stt.get_result(stream).strip().lower(),
        }

else:
    raise ValueError(mode)

for line in sys.stdin:
    print(json.dumps(run(json.loads(line))), flush=True)
