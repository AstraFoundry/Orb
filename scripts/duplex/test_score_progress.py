import copy
import json
import shutil
import tempfile
import unittest
from pathlib import Path

from score_progress import check_approval, check_mail, transitions


class ProgressTest(unittest.TestCase):
    def test_only_same_episode_and_transition_are_counted(self):
        click = {
            "op": "click",
            "at": 100,
            "end": 240,
            "before": 1,
            "after": 2,
            "input": 1,
            "status": "input_delivered:",
        }
        row = {
            "actions": [
                click,
                dict(click, before=2, after=3),
                dict(click, after=5),
                click,
            ]
        }
        results = transitions([row, copy.deepcopy(row)])
        self.assertEqual(results["same_input_from_same_view"], 4)
        self.assertEqual(results["same_input_and_transition"], 2)
        self.assertEqual(results["click_ms"]["median"], 140)
        for key in ("before", "after", "input"):
            broken = click.copy()
            del broken[key]
            with self.assertRaises(ValueError):
                transitions([{"actions": [broken]}])

    def test_failed_delivery_is_not_success(self):
        failed = {
            "op": "click",
            "at": 0,
            "end": 10,
            "before": 1,
            "input": 1,
            "status": "delivery_unknown:",
        }
        self.assertEqual(
            transitions([{"actions": [failed]}])["inputs_with_readback"], 0
        )

    def test_closed_window_is_an_attempt_without_readback(self):
        sent = {
            "op": "click",
            "before": 1,
            "input": 1,
            "status": "window_changed_after_input:",
        }
        self.assertEqual(transitions([{"actions": [sent]}])["inputs_with_readback"], 0)
        for key in ("input", "before"):
            with self.assertRaises(ValueError):
                transitions(
                    [{"actions": [{k: v for k, v in sent.items() if k != key}]}]
                )

    def test_reject_mismatched_file_and_unapproved_send(self):
        base = Path(__file__).resolve().parents[2] / "docs/quality/duplex"
        with tempfile.TemporaryDirectory() as tmp:
            d = Path(tmp) / "progress"
            d.mkdir()
            (d.parent / "native").mkdir()
            shutil.copy(base / "native/shader.mp4", d.parent / "native")
            for suffix in ("txt", "json"):
                shutil.copy(base / f"progress/repeat.{suffix}", d)
            self.assertTrue(check_mail(d, "repeat")["draft"])
            original = json.loads((d / "repeat.json").read_text())
            for change in (
                {"outbox_bytes": 1},
                {"sent_bytes": 1},
                {"attachments": []},
                {"body": "Different"},
            ):
                (d / "repeat.json").write_text(json.dumps(original | change))
                with self.assertRaises(ValueError):
                    check_mail(d, "repeat")
            (d / "repeat.json").write_text(json.dumps(original))
            (d.parent / "native/shader.mp4").write_bytes(b"other clip")
            with self.assertRaises(ValueError):
                check_mail(d, "repeat")

    def test_selection_review_and_no_change_cue(self):
        base = Path(__file__).resolve().parents[2] / "docs/quality/duplex/progress"
        trace = (base / "approval.txt").read_text()
        self.assertTrue(check_approval(base)["stale_selection_blocked"])
        with tempfile.TemporaryDirectory() as tmp:
            d = Path(tmp)
            for original, replacement in (
                ("Open · Demo.mp4", "Open"),
                ("user_takeover_or_screen_changed", "input_delivered"),
                ("declined_or_expired", "input_delivered"),
                ("I cannot verify the result.", "The draft is saved."),
            ):
                (d / "approval.txt").write_text(trace.replace(original, replacement))
                with self.assertRaises(ValueError):
                    check_approval(d)
