"""Opt-in check against a real, untouched MiniWoB++ episode."""

import json
import os
import subprocess
import sys
import time
import unittest
from pathlib import Path


@unittest.skipUnless(
    os.getenv("ORB_IT") == "1" and os.getenv("ORB_MINIWOB"),
    "requires the prepared Chromium benchmark",
)
class EndedViewTest(unittest.TestCase):
    def test_timeout_exposes_no_invented_controls_or_diagnostics(self):
        with subprocess.Popen(
            [sys.executable, "-B", str(Path(__file__).with_name("web.py"))],
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            text=True,
            env=dict(os.environ, ORB_BROWSER_VIEW="pixels"),
        ) as child:

            def request(op, **kwargs):
                print(json.dumps(dict(op=op, **kwargs)), file=child.stdin, flush=True)
                return json.loads(child.stdout.readline())

            request("start", task="text-editor", seed=41)
            self.assertTrue(request("read")["items"])
            self.assertTrue(request("preview").get("image"))
            # Let the real timer expire. No actions, injected states or DOM edits.
            deadline = time.monotonic() + 75
            while not request("score")["done"]:
                self.assertLess(time.monotonic(), deadline)
                time.sleep(1)
            self.assertEqual(request("read"), {"items": []})
            self.assertEqual(request("preview"), {})

    def test_partial_then_mixed_then_uniform_editor_selection(self):
        import web

        with web.sync_playwright() as p:
            web.browser = p.chromium.launch(
                executable_path=os.getenv("CHROMIUM", "/usr/bin/chromium"),
                headless=True,
            )
            web.page = None
            try:
                web.run({"op": "start", "task": "text-editor", "seed": 42})

                def editor():
                    return next(
                        it
                        for it in web.run({"op": "read"})["items"]
                        if it["role"] == "AXTextArea"
                    )

                field = editor()
                web.run(
                    {
                        "op": "click",
                        "at": [
                            field["X"] + field["W"] // 2,
                            field["Y"] + field["H"] // 2,
                        ],
                    }
                )

                def key(name):
                    web.page.keyboard.press(name)
                    current = editor()
                    self.assertEqual(current["value"], field["value"])
                    return current

                key("Control+End")
                tail = key("Shift+ArrowLeft")
                self.assertEqual(tail["selected_text"], field["value"][-1:])
                self.assertNotIn("weight:bold", tail["selection_style"])
                self.assertIn("weight:bold", key("Control+b")["selection_style"])
                mixed = key("Control+a")
                self.assertEqual(mixed["selected_text"], field["value"])
                self.assertFalse(mixed.get("selection_style"))
                self.assertIn("weight:bold", key("Control+b")["selection_style"])
                self.assertEqual(
                    key("Control+b")["selection_style"], tail["selection_style"]
                )
            finally:
                web.browser.close()
                web.page = None
