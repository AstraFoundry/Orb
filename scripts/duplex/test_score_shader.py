import shutil
import tempfile
import unittest
from pathlib import Path

from score_shader import distances, files, motion, samples


class ShaderTest(unittest.TestCase):
    evidence = Path(__file__).resolve().parents[2] / "docs/quality/duplex/shader"

    @unittest.skipUnless(shutil.which("ffmpeg"), "requires FFmpeg")
    def test_repeated_pattern_and_frozen_still(self):
        tiled = samples(self.evidence / "tiled1.png")
        first = samples(self.evidence / "grid1.png")
        second = samples(self.evidence / "grid2.png")
        self.assertEqual(distances(tiled), [0] * 6)
        self.assertGreater(min(distances(first)), max(distances(tiled)))
        self.assertGreater(min(distances(second)), max(distances(tiled)))
        self.assertEqual(motion(first, first), [0] * 4)
        self.assertGreater(min(motion(first, second)), 0)

    def test_file_state_without_transcripts(self):
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            for name in (
                "start.frag",
                "grid.frag",
                "repeat.frag",
                "unsaved.frag",
                "alternate.frag",
                "returned.json",
                "repeat.json",
                "unsaved.json",
            ):
                shutil.copyfile(self.evidence / name, folder / name)
            self.assertTrue(all(files(folder).values()))
            shutil.copyfile(folder / "alternate.frag", folder / "unsaved.frag")
            self.assertFalse(files(folder)["unsaved_file_unchanged"])
            shutil.copyfile(folder / "start.frag", folder / "alternate.frag")
            self.assertFalse(files(folder)["saved_file_matches_prior_buffer"])
            (folder / "unsaved.json").unlink()
            with self.assertRaises(ValueError):
                files(folder)
