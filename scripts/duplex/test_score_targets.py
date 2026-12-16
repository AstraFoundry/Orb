import json
import unittest
from pathlib import Path

from compare_flows import cohort
from score_fields import results
from score_targets import across_seeds, bindings, repeated_after_returns, score


class TargetChecks(unittest.TestCase):
    archive = Path(__file__).resolve().parents[2] / "docs/quality/duplex/targets"

    def test_report(self):
        report = score(self.archive)
        self.assertEqual(report, json.loads((self.archive / "report.json").read_text()))
        self.assertEqual(report["baseline"]["outcomes"]["completed"], 21)
        self.assertEqual(report["prior_limit_subset"]["attempts"], 5)
        for key in ("retry", "variants", "advisory", "advisory73"):
            self.assertEqual(report[key]["outcomes"]["attempts"], 39)
        combined = report["retry_across_seeds"]
        self.assertEqual((combined["completed"], combined["attempts"]), (50, 78))
        self.assertEqual(
            [len(combined[k]) for k in ("both", "one", "neither")], [22, 6, 11]
        )
        self.assertEqual(report["history"]["attempts"], 1170)
        repeats = report["history"]["repeat_after_returns"]
        self.assertEqual((repeats["completed"], repeats["attempts"]), (6, 40))

    def test_returning_is_distinct_from_repeating_an_input(self):
        def click(i):
            return {
                "status": "input_delivered",
                "op": "click",
                "before": i,
                "input": i,
                "after": i % 3 + 1,
            }

        path = [click(i) for i in (1, 2, 3, 1, 2)]
        self.assertFalse(repeated_after_returns(path))
        self.assertFalse(repeated_after_returns(path + [click(3) | {"input": 4}]))
        read = {"op": "observe", "status": "observed", "after": 3}
        self.assertTrue(repeated_after_returns(path + [read, click(3)]))
        for change in (read | {"after": 4}, click(3) | {"op": "key"}):
            self.assertFalse(repeated_after_returns(path + [change, click(3)]))

    def test_seed_does_not_cross_pair(self):
        for name, incorrect in [("retry", 73), ("variants", 42)]:
            with self.assertRaises(ValueError):
                cohort(self.archive / name, seed=incorrect)
        rows = cohort(self.archive / "retry")
        with self.assertRaises(ValueError):
            across_seeds(rows, rows)

    def test_keep_control_retries_separate_from_reward(self):
        rows = cohort(self.archive / "retry")
        outcome = results(rows)
        for row in rows.values():
            row["asr"] = "shorter"
            row["reply"] = "Task completed."
            row["proposal_issues"] = [
                {"reason": "label_mismatch"},
                {"reason": "target_limit"},
            ]
        self.assertEqual(results(rows), outcome)
        self.assertEqual(bindings(rows)["mismatch"], outcome)
        self.assertEqual(len(bindings(rows)["limit"]), 39)
        for row in rows.values():
            row["done"] = False
            row["raw"] = 1
        self.assertEqual(results(rows)["completed"], 0)
