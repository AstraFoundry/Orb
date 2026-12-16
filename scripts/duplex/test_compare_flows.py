import unittest
from pathlib import Path
from tempfile import TemporaryDirectory

from compare_flows import cohort, compare, outcome_audit, summary
from report import valid_task_clock


class FlowComparisonTest(unittest.TestCase):
    def test_only_terminal_full_reward_counts(self):
        hit = {"done": True, "raw": 1}
        partial = {"done": True, "raw": 0.75, "reply": "Completed."}
        unfinished = {"done": False, "raw": 1}
        self.assertEqual(
            compare({"a": partial, "b": hit}, {"a": hit, "b": unfinished}),
            {"gained": ["a"], "lost": ["b"], "paired_p": 1},
        )
        with self.assertRaises(ValueError):
            compare({"a": hit}, {"b": hit})
        with TemporaryDirectory() as temp, self.assertRaises(ValueError):
            cohort(Path(temp))

    def test_audit_rejects_ambiguous_labels(self):
        rows = {"a": {"done": True, "raw": -1}, "b": {"done": True, "raw": 1}}
        labels = {"complete": ["a"], "incomplete": ["b"], "unclear": []}
        result = outcome_audit(rows, labels)
        self.assertEqual(result["complete"]["miss"], 1)
        self.assertEqual(result["incomplete"]["full"], 1)
        labels["unclear"] = ["b"]
        with self.assertRaises(ValueError):
            outcome_audit(rows, labels)

    def test_task_clock_rejects_actions_outside_session(self):
        self.assertTrue(
            valid_task_clock(
                {"first_tool": 1200, "actions": [{"at": 1200, "end": 1250}]}
            )
        )
        for key in ("first_tool", "request", "first_input", "outcome"):
            self.assertFalse(valid_task_clock({key: 9223372036854}))
        for begin, end in ((-100, 0), (50, 40), (74000, 75001)):
            self.assertFalse(valid_task_clock({"actions": [{"at": begin, "end": end}]}))

    def test_archive(self):
        folder = Path(__file__).resolve().parents[2] / "docs/quality/duplex/workflows"
        results = summary(folder)
        self.assertEqual(results["runs"]["previous"]["full"], 23)
        self.assertEqual(len(results["runs"]), 5)
        for r in results["runs"].values():
            self.assertEqual(r["episodes"], 39)
