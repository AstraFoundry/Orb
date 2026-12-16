import json
import unittest
from pathlib import Path

from score_acceptance import claims, outcomes, recording, score

folder = Path(__file__).resolve().parents[2] / "docs/quality/duplex"


class Acceptance(unittest.TestCase):
    def test_archive_from_original_artifacts(self):
        self.assertEqual(
            score(folder), json.loads((folder / "acceptance/report.json").read_text())
        )

    def test_partial_and_unknown_stay_in_denominator(self):
        self.assertEqual(
            outcomes(["partial", "unresolved", "failed"]),
            {"attempts": 3, "completed": 0, "failed": 1, "partial": 1, "unresolved": 1},
        )
        for invalid in ([], ["passed harness"]):
            with self.assertRaises(ValueError):
                outcomes(invalid)

    def test_follow_up_never_contributes_to_one_request_latency(self):
        def attempt(status, requests, ms):
            return {
                "outcome": status,
                "diagnostics": {
                    "requests": requests,
                    "after_save_reviews": 0,
                    "save_ms": ms,
                },
            }

        result = recording(
            [
                attempt("completed", 1, 1800),
                attempt("completed", 2, 200),
                attempt("failed", 1, 90),
                attempt("needs_review", 1, None),
            ]
        )
        self.assertEqual(result["attempts"], 4)
        self.assertEqual(result["completed"], 2)
        self.assertEqual(result["completed_with_one_request"], 1)
        self.assertEqual(result["one_request_successes"]["save_ms"]["median"], 1800)
        self.assertEqual(result["one_request_successes"]["final_pcm_ms"]["n"], 0)

    def test_identical_answers_can_cover_opposite_results(self):
        rows = [
            {"task": "alpha", "done": True, "raw": 0, "reply": "Done"},
            {"task": "beta", "done": True, "raw": 1, "reply": "Done"},
            {"task": "gamma", "done": True, "raw": 1, "reply": "Not sure"},
        ]
        review = {"complete": ["Done"], "unclear": ["Not sure"], "incomplete": []}
        result = claims(rows, review)
        self.assertEqual(result["complete"], {"full": 1, "miss": 1})
        self.assertEqual(result["unclear"], {"full": 1, "miss": 0})
        for altered in (review | {"incomplete": ["Done"]}, review | {"complete": []}):
            with self.assertRaises(ValueError):
                claims(rows, altered)
        with self.assertRaises(ValueError):
            claims(rows + rows[:1], review)
