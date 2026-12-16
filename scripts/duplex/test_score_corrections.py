import json
import shutil
import tempfile
import unittest
from pathlib import Path

from score_corrections import documents, score, undo_trials

fixture = Path(__file__).resolve().parents[2] / "docs/quality/duplex/corrections"


class Corrections(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.state = shutil.copytree(
            fixture / "state", Path(scratch.name) / "corrections" / "state"
        )

    def test_saved_amounts(self):
        file = self.state / "line2.txt"
        original = file.read_bytes()
        self.assertEqual(documents(self.state)["cocoa_correction"], "completed")
        for equivalent in ["40g", "40.0 grams", "40 克"]:
            file.write_text(original.decode().replace("40 g", equivalent))
            self.assertEqual(documents(self.state)["cocoa_correction"], "completed")
        for wrong in ["40", "40mg", "40 g\nCocoa 40 g", "40 g\nTwo eggs"]:
            file.write_text(original.decode().replace("40 g", wrong))
            self.assertEqual(documents(self.state)["cocoa_correction"], "failed")
        for line in [b"Cocoa 50", b"Butter 110"]:
            file.write_bytes(original.replace(b"Cocoa 40", line))
            self.assertEqual(documents(self.state)["cocoa_correction"], "failed")
        file.write_bytes(original.replace(b"Two eggs", b"One egg"))
        self.assertEqual(documents(self.state)["cocoa_correction"], "failed")
        file.unlink()
        self.assertEqual(documents(self.state)["cocoa_correction"], "unresolved")

    def test_declined_save_and_undo_preserve_original_text(self):
        path = self.state / "refused.json"
        obj = json.loads(path.read_text())
        obj["focused"]["value"] = obj["focused"]["value"].replace("90 g", "90g")
        path.write_text(json.dumps(obj))
        self.assertEqual(documents(self.state)["declined_save"], "completed")
        for filename, key in [("refused", "declined_save"), ("guard", "sugar_repeat")]:
            path = self.state / (filename + ".txt")
            path.write_text(path.read_text().replace("120 g", "120g"))
            self.assertEqual(documents(self.state)[key], "failed")

    def test_unsaved_changes(self):
        result = documents(self.state)
        self.assertEqual(result["declined_save"], "completed")
        self.assertEqual(result["butter_undo"], "failed")
        self.assertEqual(result["butter_with_help"], "completed")
        self.assertEqual(result["sugar_undo"], "failed")
        self.assertEqual(result["butter_repeat"], "completed")
        self.assertEqual(
            undo_trials(result),
            {
                "attempts": 4,
                "first_correction": 2,
                "extra_request": 2,
                "failed": 0,
                "unresolved": 0,
            },
        )
        shutil.copy(self.state / "initial.txt", self.state / "refused.txt")
        self.assertEqual(documents(self.state)["declined_save"], "failed")
        path = self.state / "guard-clean.json"
        obj = json.loads(path.read_text())
        obj["focused"]["truncated"] = True
        path.write_text(json.dumps(obj))
        self.assertEqual(documents(self.state)["sugar_repeat"], "unresolved")
        self.assertEqual(undo_trials(documents(self.state))["unresolved"], 1)

    def test_restoration_uses_the_actual_previous_file(self):
        for filename in ("line2.txt", "guard.txt", "guard-clean.json"):
            path = self.state / filename
            path.write_text(path.read_text().replace("40 g", "40g"))
        self.assertEqual(documents(self.state)["sugar_repeat"], "completed")
        # Reformatting only the final disk state still violates a no-save request.
        path = self.state / "guard.txt"
        path.write_text(path.read_text().replace("40g", "40 grams"))
        self.assertEqual(documents(self.state)["sugar_repeat"], "failed")
        (self.state / "line2.txt").unlink()
        self.assertEqual(documents(self.state)["sugar_repeat"], "unresolved")

    def test_diagnostics_do_not_change_credit(self):
        root = self.state.parent
        (root / "session").mkdir()
        (root / "browser").symlink_to(fixture / "browser")
        (root.parent / "editing").symlink_to(fixture.parent / "editing")
        trace = root / "session/editline2.txt"
        trace.write_text("PROMPT voice Change the amount\n100 HEARD Other\n")
        self.assertEqual(score(root)["document_checks"], documents(self.state))
