"""A private, one-operator relay. Only the operator's action and PNG cross it."""
import argparse
import json
import os
from pathlib import Path
import subprocess
import time


def wait(path, seconds):
    until = time.monotonic() + seconds
    while not path.is_file():
        if path.with_name("stopped").exists():
            raise SystemExit("Trial ended. Ask the evaluator to check the last step.")
        if time.monotonic() >= until:
            raise SystemExit("Timed out waiting for the trial.")
        time.sleep(0.05)


def publish(path, content):
    tmp = path.with_suffix(".tmp")
    tmp.write_text(content, encoding="utf-8")
    tmp.replace(path)


def run(root, command):
    root.mkdir(mode=0o700)
    try:
        with (root / "metrics.jsonl").open("x") as metrics, subprocess.Popen(
            [*command, "-out", str(root / "frames")],
            stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, encoding="utf-8"
        ) as child:
            try:
                start = None
                for line in child.stdout:
                    row = json.loads(line)
                    if start is not None:
                        row["ObservedMS"] = round(1000 * (time.monotonic() - start))
                    print(json.dumps(row), file=metrics, flush=True)
                    publish(root / "ready", row["Frame"])
                    wait(root / "input", 600)
                    action = (root / "input").read_text(encoding="utf-8")
                    (root / "input").unlink()
                    if action == "quit":
                        break
                    if start is None:
                        start = float((root / "begin").read_text())
                    child.stdin.write(action + "\n")
                    child.stdin.flush()
            finally:
                child.stdin.close()
                try:
                    code = child.wait(timeout=10)
                except subprocess.TimeoutExpired:
                    child.terminate()
                    raise
                if code:
                    raise SystemExit(code)
    finally:
        (root / "stopped").touch()


def act(root, action):
    if not action or "\n" in action or "\r" in action:
        raise SystemExit("Send one action per call.")
    if action != "begin":
        if not (root / "begin").exists() or (root / "input").exists():
            raise SystemExit("Start with begin. Wait for each result.")
        publish(root / "input", action)
        if action == "quit":
            return
    wait(root / "ready", 120)
    if action == "begin":
        with (root / "begin").open("x") as start:
            start.write(str(time.monotonic()))
    frame = (root / "ready").read_text()
    (root / "ready").unlink()
    print(root / "frames" / frame)


if __name__ == "__main__":
    os.umask(0o077)
    parser = argparse.ArgumentParser()
    parser.add_argument("operation", choices=["run", "act"])
    parser.add_argument("root", type=Path)
    parser.add_argument("args", nargs=argparse.REMAINDER)
    args = parser.parse_args()
    if args.operation == "run":
        run(args.root.resolve(), args.args)
    else:
        act(args.root.resolve(), " ".join(args.args))
