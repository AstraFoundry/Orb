"""Run spoken prompts and save unmodified X11 evidence on an isolated desktop."""

import argparse
import getpass
import json
import os
import queue
import re
import subprocess
import threading
import time
from pathlib import Path


def drive(binary, steps, output, switch_to=None):
    display = os.getenv("DISPLAY", "")
    if not re.fullmatch(r":\d+", display) or display != os.getenv("ORB_TEST_DISPLAY"):
        raise ValueError("requires a disposable ORB_TEST_DISPLAY")
    if not steps or any(not text.strip() or not text.isprintable() or
                        trigger not in ("DONE false", "REVIEW ", "OVERLAP_READY", "PAINT ", "PAINT 0 preview true")
                        for text, trigger in steps):
        raise ValueError("expected spoken requests with a supported event")
    if switch_to is not None and (switch_to <= 0 or len(steps) != 2):
        raise ValueError("switching requires two turns and a second X11 window")
    secret = getpass.getpass("DeepSeek test credential: ")
    if not secret:
        raise ValueError("missing credential")
    output.mkdir(mode=0o700, parents=True, exist_ok=False)
    events = queue.Queue()
    lock = threading.Lock()
    start = time.monotonic()

    def log(line):
        with lock:
            stamp = round((time.monotonic() - start) * 1000)
            with (output / "trace.txt").open("a") as trace:
                print(stamp, line.replace(secret, "[redacted]"), file=trace)

    def shot(name):
        focus = subprocess.check_output(["xdotool", "getwindowfocus"], text=True).strip()
        log(f"FOCUS {focus} {name}")
        subprocess.run(["import", "-window", "root", output / f"{name}.png"],
                       check=True, timeout=5)

    env = dict(os.environ, ORB_BENCH_PIXELS="1", ORB_LIVE="1", ORB_BENCH_INK="1",
               ORB_BENCH_SIGNAL="1", ORB_BENCH_VOICE="deepseek", ORB_SPEECH="1",
               ORB_NATIVE_SPEAKER="en", ORB_BENCH=str(Path(__file__).resolve().parent))
    log("SOURCE " + binary.name)
    shot("before")
    proc = subprocess.Popen([binary.resolve(), "-test.run", "^TestNativeDesktop$",
                             "-test.v", "-test.timeout=170s"], stdin=subprocess.PIPE,
                            stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                            env=env, text=True)

    def read():
        for line in proc.stdout:
            line = line.strip()
            if line:
                log(line)
                events.put(line)
        events.put(None)

    def send(line):
        log("USER " + line)
        proc.stdin.write(line + "\n")
        proc.stdin.flush()

    def wait(token, seconds):
        deadline = time.monotonic() + seconds
        while time.monotonic() < deadline:
            try:
                line = events.get(timeout=max(0.1, deadline - time.monotonic()))
            except queue.Empty:
                return False
            if line is None:
                raise RuntimeError("trial ended before the requested event")
            if token in line:
                return True
            if "DONE false" in line or line.startswith("ERROR "):
                return False
        return False

    reader = threading.Thread(target=read)
    reader.start()
    try:
        proc.stdin.write(secret + "\n")
        proc.stdin.flush()
        if not wait("READY", 20):
            raise RuntimeError("voice runtime unavailable")
        for text, _ in steps:
            send("prepare " + text)
            if not wait("CLIP READY", 22):
                raise RuntimeError("speech synthesis failed")
        for i, (text, token) in enumerate(steps, 1):
            send("voice " + text)
            ok = wait(token, 65)
            log(f"OBSERVED {token} {ok}")
            time.sleep(0.03 if token.endswith("preview true") else 0.16)
            shot(f"stage{i}")
            if not ok:
                break
            if i == 1 and switch_to is not None:
                target = str(switch_to)
                if subprocess.check_output(["xdotool", "getwindowfocus"], text=True).strip() == target:
                    raise ValueError("select a different foreground window")
                log(f"USER_SWITCH {target}")
                subprocess.run(["xdotool", "windowactivate", "--sync", target],
                               check=True, timeout=4)
                time.sleep(0.18)
                shot("switched")
                if subprocess.check_output(["xdotool", "getwindowfocus"], text=True).strip() != target:
                    raise RuntimeError("focus moved away from the selected window")
    finally:
        if proc.poll() is None:
            send("quit")
            try:
                proc.wait(timeout=8)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait()
        reader.join(timeout=5)
    if proc.returncode:
        raise RuntimeError("inspect the trial trace")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("steps", type=json.loads, help="JSON array of [utterance, event] pairs")
    parser.add_argument("--switch-to", type=int, help="activate this X11 window between the two clips")
    args = parser.parse_args()
    drive(args.binary, args.steps, args.output, args.switch_to)
