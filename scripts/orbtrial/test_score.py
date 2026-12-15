"""Offline regression checks. Run with unittest discover from this directory."""
import json
from copy import deepcopy
from pathlib import Path
import tempfile
import unittest

import score


class ReviewTest(unittest.TestCase):
    def setUp(self):
        self.data = json.loads((score.ROOT / "baseline.json").read_text())
        self.runs = self.data["runs"]

    def test_iteration_log(self):
        for version, failures, language in [
            (2, "CH", 84.4), (3, "BH", 100), (4, "AH", 100),
            (5, "CH", 92.2), (6, "B", 98.2), (7, "", 100),
        ]:
            with self.subTest(version=version):
                path = score.ROOT / f"revision-v{version}.json"
                result = score.score(json.loads(path.read_text()))
                self.assertEqual(result["coverage"], "9/9")
                self.assertEqual(result["failed"], list(failures))
                self.assertEqual(result["reader_items"], 7 if version == 6 else 8)
                self.assertEqual(result["language_percent"], language)

    def test_baseline(self):
        result = score.score(self.data)
        self.assertEqual(result["passed"], ["A", "C", "E", "G"])
        self.assertEqual(result["strict_percent"], 44.4)
        self.assertEqual(result["points"], [16, 16, 12, 12])
        self.assertEqual(result["agreed_bits"], 30)
        self.assertEqual(result["voice_first_audio_median_ms"], 3495)
        self.assertEqual(result["setup"]["A"]["home_ms"], 61209)

    def test_worker_requires_measured_completion(self):
        run = self.runs["I"]
        run["checks"] = "111"
        for event in ([0, 0, "completed"], [1, 0, "completed"], [1, 1, "running"]):
            run["worker"] = event
            self.assertIn("I", score.score(self.data)["failed"])
        run["worker"] = [1, 1, "completed"]
        self.assertIn("I", score.score(self.data)["passed"])

    def test_missing_case_withholds_overall(self):
        del self.runs["B"]
        self.assertNotIn("strict_percent", score.score(self.data))

    def test_exposure_clock_is_separate(self):
        run = self.runs["A"]
        run["observed_ms"] = [0] + [s[1] - 30000 for s in run["steps"][1:]]
        run["understood_frame"] = 0
        result = score.score(self.data)
        self.assertEqual(result["from_begin"]["A"]["frame_ms"], 0)
        self.assertEqual(result["from_begin"]["A"]["home_ms"], 68414)
        self.assertEqual(result["setup"]["A"]["home_ms"], 61209)
        run["understood_frame"] = 13
        with self.assertRaises(ValueError):
            score.score(self.data)

    def test_reliability_uses_only_distinct_attempts(self):
        with self.assertRaisesRegex(ValueError, "repeated trace"):
            score.reliability([self.data, self.data])
        with self.assertRaisesRegex(ValueError, "single build"):
            score.reliability([self.data, dict(self.data, source="another")])
        reviews = [self.data]
        for i in range(1, 4):
            extra = deepcopy(self.runs["E"])
            extra["steps"][-1][1] += i
            if i == 3:
                extra["checks"] = "10"
            reviews.append(dict(self.data, runs={"E": extra}))
        out = score.reliability(reviews)
        self.assertEqual(out["cases"]["E"]["pass3"], 0.25)
        self.assertIsNone(out["cases"]["I"]["pass3"])
        self.assertEqual(out["pass3_coverage"], "1/9")
        self.assertNotIn("pass3_percent", out)

    def test_invalid_review(self):
        for key, value in (("checks", "??"), ("ease", 8), ("evidence", "")):
            with self.subTest(key=key), self.assertRaises(ValueError):
                score.score(dict(self.data, runs={"E": dict(self.runs["E"], **{key: value})}))

    def test_bad_timing(self):
        self.runs["B"]["steps"][12][4] = 10000
        with self.assertRaises(ValueError):
            score.score(self.data)

    def test_no_audio(self):
        self.runs["C"]["steps"][2][4:7] = [0, 5000, 0]
        self.assertIn("C", score.score(self.data)["failed"])

    def test_collect_without_content(self):
        with tempfile.TemporaryDirectory() as tmp:
            case = Path(tmp) / "E"
            case.mkdir()
            row = dict(Frame="00.png", ElapsedMS=0, Action="screen", StepMS=20,
                       Submitted=False, Text="private")
            (case / "metrics.jsonl").write_text(json.dumps(row))
            data = score.collect(case.parent)
            self.assertNotIn("private", json.dumps(data))
            self.assertEqual(data["runs"]["E"]["checks"], "??")
            with self.assertRaises(ValueError):
                score.score(data)
