"""Synthetic positive controls and adversarial traces. No provider or display."""

import hashlib
import json
import tempfile
import unittest
from pathlib import Path

import numpy as np
from PIL import Image

from check import check, continuity, veto


class FrameTests(unittest.TestCase):
    def setUp(self):
        self.blank = np.zeros((32, 48, 4), np.uint8)
        self.field = self.blank.copy()
        self.field[2:-2, 10:-10] = [255, 211, 8, 255]
        self.horizontal = self.field.copy()
        self.horizontal[5:30:6, 12:36] = [0, 0, 0, 255]
        self.grid = self.horizontal.copy()
        self.grid[5:30, 12:36:5] = [0, 0, 0, 255]
        y, x = np.ogrid[:32, :48]
        self.mask = (x - 24)**2 + (y - 16)**2 < 8**2
        self.red, self.blue = self.blank.copy(), self.blank.copy()
        self.red[self.mask] = [255, 0, 0, 255]
        self.blue[self.mask] = [0, 0, 255, 255]

    def test_grid_undercoat_and_crossings(self):
        frames = [self.field, self.horizontal, self.grid]
        self.assertIsNone(continuity("grid", self.blank, frames, self.grid))
        rogue = self.field.copy()
        rogue[self.mask] = self.blue[self.mask]
        for bad in [self.blank, self.blue, self.field, rogue]:
            self.assertIsNotNone(continuity("grid", self.blank, [self.grid, bad, self.grid], self.grid))

    def test_recolor_preserves_neighbors_and_never_rewinds(self):
        before, after = self.red.copy(), self.blue.copy()
        before[:, 1] = after[:, 1] = [0, 255, 0, 255]
        halfway = before.copy()
        halfway[:16] = after[:16]
        self.assertIsNone(continuity("recolor", before, [halfway, after], after))
        for frames in [[self.grid, after], [self.blank, after], [halfway, before, after],
                       [self.blue, after], [before, before], []]:
            self.assertIsNotNone(continuity("recolor", before, frames, after))
        self.assertIsNotNone(continuity("recolor", before, [self.blue], self.blue))

    def test_creation_and_addition(self):
        half = self.red.copy()
        half[16:] = 0
        self.assertIsNone(continuity("create", self.blank, [half, self.red], self.red))
        for bad in [self.blue, self.field, self.blank]:
            self.assertIsNotNone(continuity("create", self.blank, [half, bad, self.red], self.red))
        with_mark = self.grid.copy()
        with_mark[self.mask] = self.red[self.mask]
        self.assertIsNone(continuity("add", self.grid, [with_mark], with_mark))
        self.assertIsNotNone(continuity("add", self.grid, [self.red, with_mark], with_mark))
        self.assertIsNone(continuity("clear", with_mark, [self.blank], self.blank))
        self.assertIsNotNone(continuity("clear", self.blank, [self.blank], self.blank))


class VetoTests(unittest.TestCase):
    def test_explicit_answer_without_actions(self):
        def reply(text):
            return {"event": "reply", "data": {"reply": text, "state": "done"}}

        good = reply("It’s blue.")
        scene = {"mark": 1}
        args = (["it's blue"], scene, scene, False)
        self.assertIsNone(veto([good], *args))
        for log in [[], [good, good], [reply("")], [reply("It's red.")],
                    [reply("It's blue. I repainted it.")], [reply("It's not blue.")]]:
            self.assertIsNotNone(veto(log, *args))
        for action in ("host", "denied", "drawing", "receipt"):
            self.assertIsNotNone(veto([{"event": action}, good], *args))
        self.assertIsNotNone(veto([good], ["it's blue"], scene, scene, True))
        self.assertIsNotNone(veto([good], ["it's blue"], scene, {}, False))

    def test_trace_reconciliation(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            answers = {"sample": ["create", {"veto": ["blue"]}]}
            first, second = ({"case": "sample", "turn": n} for n in (1, 2))
            scene = {"marks": ["a"]}
            png = root / "paint.png"
            Image.new("RGBA", (8, 8), "blue").save(png)
            digest = hashlib.sha256(png.read_bytes()).hexdigest()
            events = []
            for key in (first, second):
                events.extend([dict(key, event="input"), dict(key, event="reply",
                               data={"state": "done", "reply": "Blue!"})])
                (root / f"sample-{key['turn']}.json").write_text(json.dumps(scene))

            def write(name, rows):
                (root / name).write_text("".join(json.dumps(r) + "\n" for r in rows))

            marker = dict(second, unchanged=True)
            write("events.jsonl", events)
            write("frames.jsonl", [dict(first, scene=scene), marker])
            record = dict(first, n=0, png=png.name, sha256=digest)
            write("rendered.jsonl", [record, marker])
            self.assertTrue(all(row["passed"] for row in check(answers, root, root)))
            (root / "sample-2.json").write_text("{}")
            self.assertFalse(list(check(answers, root, root))[-1]["passed"])
            write("rendered.jsonl", [dict(record, sha256="wrong"), marker])
            self.assertFalse(list(check(answers, root, root))[0]["passed"])
            write("rendered.jsonl", [record])
            with self.assertRaises(ValueError):
                list(check(answers, root, root))


if __name__ == "__main__":
    unittest.main()
