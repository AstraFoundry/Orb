import copy
import json
import re
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from score_capture import clock, grade_draft, measure, summary


class CaptureTest(unittest.TestCase):
    def setUp(self):
        self.folder = (
            Path(__file__).resolve().parents[2] / "docs/quality/duplex/capture"
        )
        self.goals = json.loads((self.folder / "goals.json").read_text())
        self.draft = json.loads((self.folder / "trial-7.json").read_text())
        self.clip = self.folder / self.goals["trials"]["7"]["recording"]

    def grade(self, draft, intent="demo"):
        return grade_draft(draft, self.clip, intent, self.goals["notes"])[0]

    def test_saved_intent_is_independent_of_recognition(self):
        self.assertEqual(self.grade(self.draft), "completed")
        for note in ["Here's the demo.", "HERE’S the demo!", "here is the demo"]:
            self.assertEqual(self.grade(self.draft | {"body": note}), "completed")
        self.assertEqual(self.grade(self.draft, "revision"), "failed")
        self.assertEqual(self.grade(self.draft | {"body": ""}), "failed")
        self.assertEqual(
            self.grade(self.draft | {"body": "Demo attached."}), "needs_review"
        )

    def test_wrong_file_thread_recipient_or_delivery(self):
        bad_hash = copy.deepcopy(self.draft)
        bad_hash["attachments"][0]["sha256"] = "0" * 64
        for broken in [
            bad_hash,
            self.draft | {"attachments": []},
            self.draft | {"sent_bytes": 1},
            self.draft | {"outbox_bytes": 1},
            self.draft | {"reply_to_id": "<other@example.invalid>"},
        ]:
            self.assertEqual(self.grade(broken), "failed")
        for header in ["to", "cc", "bcc"]:
            self.assertEqual(
                self.grade(self.draft | {header: "other@example.invalid"}), "failed"
            )
        self.assertEqual(
            self.grade(
                self.draft | {"to": self.draft["to"] + ", other@example.invalid"}
            ),
            "failed",
        )
        renamed = copy.deepcopy(self.draft)
        renamed["attachments"][0]["name"] = "demo.mp4"
        self.assertEqual(
            self.grade(renamed | {"to": "kate@example.invalid"}), "completed"
        )

    @patch("score_capture.video", return_value=45)
    def test_trace_text_or_extra_proposals_cannot_change_outcome(self, _video):
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)

            def score():
                return measure(
                    folder, "7", self.goals["trials"]["7"], self.goals["notes"]
                )

            log = folder / "trial-7.txt"
            trace = (self.folder / log.name).read_text()
            log.write_text(trace)
            draft = folder / "trial-7.json"
            draft.write_text(json.dumps(self.draft))
            self.assertEqual(score()["outcome"], "needs_review")
            (folder / self.clip.name).write_bytes(self.clip.read_bytes())
            self.assertEqual(score()["outcome"], "completed")
            for change in [
                re.sub(r"(?m)^\d+ HEARD .*", "17 HEARD wrong words", trace),
                re.sub(r"(?m)^\d+ REVIEW type .*", "", trace),
                trace.replace(
                    " DONE false", " REVIEW click Send Later\n100000 DONE false"
                ),
            ]:
                log.write_text(change)
                self.assertEqual(score()["outcome"], "completed")
            self.assertEqual(score()["diagnostics"]["send_proposals"], 1)
            log.write_text(trace)
            draft.write_text(json.dumps(self.draft | {"outbox_bytes": 1}))
            self.assertEqual(score()["outcome"], "failed")

    def test_pending_and_failed_trials_remain_in_the_denominator(self):
        rows = [
            {
                "outcome": status,
                "diagnostics": {"requests": requests, "after_save_reviews": 0},
            }
            for status, requests in [
                ("completed", 1),
                ("completed", 3),
                ("failed", 1),
                ("needs_review", 1),
            ]
        ]
        report = summary(rows)
        self.assertEqual(report["completion_rate"], 0.5)
        self.assertEqual(report["completed_with_one_request"], 1)
        self.assertEqual(report["completed_with_follow_up"], 1)

    def test_speech_clock_excludes_synthesis_and_leading_silence(self):
        turn = "500 CLIP_MS 2000\n3700 HEARD example\n4700 REVIEW step\n"
        self.assertEqual(clock(turn), (700, 2700, 1000, 2000))
        for corrupt in [
            turn + turn,
            turn.replace("4700", "3000"),
            turn.replace("3700", "2600"),
        ]:
            with self.assertRaises(ValueError):
                clock(corrupt)
