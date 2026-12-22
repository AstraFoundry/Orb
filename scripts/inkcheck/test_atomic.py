"""Adversarial examples for the optional whole-frame protocol."""

import unittest

import numpy as np

from atomic import atomic
from check import continuity


class AtomicTests(unittest.TestCase):
    def setUp(self):
        self.empty = np.zeros((32, 64, 4), np.uint8)
        self.red = self.empty.copy()
        self.red[6:26, 4:24] = [235, 40, 40, 255]
        self.blue = self.red[:, :, [2, 1, 0, 3]].copy()

    def compare(self, op, start, frames, extra_passes):
        args = (op, start, frames, frames[-1])
        self.assertIsNone(continuity(*args))
        self.assertEqual(atomic(*args) is None, extra_passes)

    def test_small_mark_fade_and_incremental_fade(self):
        def alpha(n):
            frame = self.red.copy()
            frame[6:26, 4:24, 3] = n
            return frame

        faint = self.red.copy()
        faint[6:26, 4:24] = [255, 0, 255, 1]
        self.compare("create", self.empty, [self.red, faint, self.red], False)
        self.compare("create", self.empty, [alpha(n) for n in (255, 180, 127, 255)], False)
        self.compare("create", self.empty, [alpha(n) for n in (255, 128, 255)], True)

    def test_visible_loss_on_opaque_canvas(self):
        canvas = self.empty.copy()
        canvas[:] = [240, 240, 240, 255]
        added = canvas.copy()
        added[8:14, 8:14] = [0, 0, 0, 255]
        faint = canvas.copy()
        faint[8:14, 8:14] = [239, 239, 239, 255]
        # The substrate color is close enough to the intermediate mark for
        # the base pen-tip exception. Alpha stays opaque throughout.
        self.compare("add", canvas, [added, faint, added], False)
        self.compare("add", canvas, [faint, added], True)

    def test_checkerboard_and_partial_clear(self):
        y, x = np.indices(self.empty.shape[:2])
        for op, end in [("recolor", self.blue), ("clear", self.empty)]:
            mixed = np.where(((x + y) % 2 == 0)[:, :, None], self.red, end)
            self.compare(op, self.red, [mixed, end], False)
            self.compare(op, self.red, [self.red, end, end], True)

    def test_move_on_opaque_canvas(self):
        field = self.empty.copy()
        field[:] = [245, 245, 230, 255]
        old, new = field.copy(), field.copy()
        old[6:26, 4:24] = new[6:26, 40:60] = [235, 40, 40, 255]
        both = old.copy()
        both[6:26, 40:60] = new[6:26, 40:60]
        for bad in (both, field):
            self.compare("replace", old, [bad, new], False)
        self.compare("replace", old, [old, old, new, new], True)

    def test_moving_tip_and_progressive_stroke(self):
        half = self.red.copy()
        half[:, 14:] = 0
        tip = half.copy()
        tip[10, 3] = self.red[10, 4]
        self.compare("create", self.empty, [tip, half, self.red], True)


if __name__ == "__main__":
    unittest.main()
