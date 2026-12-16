"""Time a sequence of read-only guidance requests on an isolated X11 desktop.

Run from the Orb repository root. The existing native driver prompts for a
key through a private pipe. No approval is ever granted. An optional
"on-review voice ..." line starts prepared audio on the first pending
review. "on-audio voice ..." starts audio at the first response buffer.
"on-overlap voice ..." waits for energy in the expected overlap window.
Any subsequent review is declined. Only use disposable
data because the native test prints prompts, control labels and transcripts.
"""

import getpass
import pathlib
import subprocess
import sys
import time


def run(filename):
    if not sys.stdin.isatty():
        raise SystemExit("Run from a terminal so the key stays hidden.")
    requests = pathlib.Path(filename).read_text().splitlines()
    position = 0
    key = getpass.getpass("DeepSeek test key: ")
    if not key:
        raise SystemExit("A test key is required.")
    with subprocess.Popen(
        ["bash", "scripts/duplex/run.sh", "native"],
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        text=True,
    ) as child:

        def send(line):
            child.stdin.write(line + "\n")
            child.stdin.flush()

        send(key)
        del key
        start = time.monotonic()
        finished = False
        for raw in child.stdout:
            line = raw.rstrip()
            elapsed = round((time.monotonic() - start) * 1000)
            print(elapsed, line, flush=True)
            if finished:
                continue
            request = requests[position] if position < len(requests) else None
            if request and (
                line.endswith("AUDIO")
                and request.startswith("on-audio voice ")
                or line == "OVERLAP_READY"
                and request.startswith("on-overlap voice ")
            ):
                position += 1
                print("INTERRUPT", request, flush=True)
                send(request.split(" ", 1)[1])
            elif line.startswith("REVIEW "):
                if request and request.startswith("on-review voice "):
                    position += 1
                    print("INTERRUPT", request, flush=True)
                    send(request.removeprefix("on-review "))
                else:
                    send("no")
            elif line in ("READY", "CLIP READY") or " DONE " in line:
                if request is None:
                    finished = True
                    send("quit")
                    continue
                position += 1
                if request.startswith(("on-review ", "on-audio ", "on-overlap ")):
                    send("quit")
                    raise SystemExit("No matching trigger before completion.")
                if not request or request in ("yes", "no", "view", "stop", "quit"):
                    send("quit")
                    raise SystemExit("Expected a nonempty guidance request.")
                print("PROMPT", request, flush=True)
                start = time.monotonic()
                send(request)
        if child.wait() or not finished:
            raise SystemExit("Incomplete trial. Inspect the trace.")


if __name__ == "__main__":
    run(sys.argv[1])
