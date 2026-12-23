"""Keep the planned denominator separate from the available observations."""

import json
from pathlib import Path
import tempfile
import unittest

import trial_report


class ReportTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.case = self.root / "sample" / "test-case-42"
        self.case.mkdir(parents=True)
        self.turn = self.case / "turn-01.json"
        self.plan = dict(
            pixels=["pixels"],
            reviews=[dict(key="key", grades=["grades"])],
            attempts=[dict(name="v1", folder="sample", sha256="build", model="actor",
                           cases={"test-case": dict(turns=2, speech=True)})])
        (self.root / "key").write_text(json.dumps({"Q": str(self.case)}))
        (self.root / "grades").write_text("Q\t1\tfail\tUnrelated response\n")
        self.pixel = dict(file=str(self.turn), status="contributes", hidden=0,
                          components=[dict(peak=255, pixels=3)])
        (self.root / "pixels").write_text(json.dumps(self.pixel))
        (self.case / "build.json").write_text(json.dumps(dict(
            actor="actor", sha256="build", scenario="test-case", speech=True)))
        (self.case / "settings.json").write_text(json.dumps(dict(
            model="actor", realtime="cascade", visual="live", speech=True)))
        (self.case / "result.json").write_text(json.dumps(dict(
            expected_turns=2, machine_checks_passed=True)))
        self.turn.write_text(json.dumps(dict(
            input="Question", response="Unrelated", geometry_error="", delivery_error="",
            interrupted=False, pcm_samples=121, spoken=0)))

    def rows(self):
        return list(trial_report.report(self.root, self.plan))

    def test_missing_actions_and_replies_do_not_inherit_a_chain_pass(self):
        seen, absent = self.rows()
        self.assertTrue(seen["verified"] and seen["execution"] and seen["original_chain"])
        self.assertFalse(seen["delivered"])
        self.assertEqual(seen["grade"], "fail")
        self.assertFalse(absent["observed"] or absent["execution"] or absent["delivered"])
        self.assertEqual(absent["grade"], "unscored")
        self.assertEqual(absent["pixels"], "missing")

    def test_wrong_model_and_launch_failure_stay_in_the_inventory(self):
        self.plan["attempts"][0]["model"] = "other"
        self.plan["attempts"][0]["cases"]["never-launched"] = dict(turns=5, speech=False)
        rows = self.rows()
        self.assertEqual(len(rows), 7)
        self.assertFalse(any(r["verified"] for r in rows))

    def test_reject_duplicate_or_unscheduled_evidence(self):
        self.plan["pixels"].append("pixels")
        with self.assertRaises(ValueError):
            self.rows()
        self.plan["pixels"].pop()
        (self.case / "turn-03.json").write_text("{}")
        with self.assertRaises(ValueError):
            self.rows()

    def test_reject_inconsistent_visibility(self):
        self.pixel["components"] = []
        (self.root / "pixels").write_text(json.dumps(self.pixel))
        with self.assertRaises(ValueError):
            self.rows()

    def test_preserve_original_and_schedule_visual_results_separately(self):
        spec = self.plan["attempts"][0]["cases"]["test-case"]
        spec["visibility"] = {"1": {"components": 2, "occluded": 1}, "2": {"reveal_from": 1}}
        reveal = self.case / "turn-02.json"
        reveal.write_bytes(self.turn.read_bytes())
        fingerprint = "f" * 64
        cover = dict(peak=255, pixels=4)
        under = dict(peak=0, pixels=0, isolated_alpha=255,
                     restored=dict(peak=255, pixels=3, fingerprint=fingerprint))
        occluded = dict(file=str(self.turn), status="occluded", hidden=1,
                        occluded=1, legacy_status="invisible", components=[under, cover])
        visible = dict(file=str(reveal), status="contributes", hidden=0,
                       components=[dict(peak=255, pixels=3, exposed=fingerprint)])
        (self.root / "pixels").write_text(json.dumps(occluded) + "\n" + json.dumps(visible))
        first, second = self.rows()
        self.assertEqual(first["legacy_pixels"], "invisible")
        self.assertEqual(first["visual_check"], "pass")
        self.assertEqual(first["grade"], "fail")
        self.assertEqual(second["visual_check"], "pass")
        self.assertEqual(second["grade"], "unscored")
        legacy = list(trial_report.report(self.root, self.plan, legacy=True))
        self.assertEqual(legacy[0]["pixels"], "invisible")
        self.assertNotIn("visual_check", legacy[0])
        spec["visibility"]["1"]["components"] = 3
        self.assertEqual([r["visual_check"] for r in self.rows()], ["fail", "fail"])
        (self.root / "pixels").write_text(json.dumps(visible))
        self.assertEqual([r["visual_check"] for r in self.rows()], ["missing", "fail"])

    def test_invalid_or_incomplete_visual_expectation(self):
        spec = self.plan["attempts"][0]["cases"]["test-case"]
        for schedule in ({"0": {"occluded": 1}}, {"1": {"occluded": True}},
                         {"1": {"occluded": -1}}, {"2": {"reveal_from": 1}},
                         {"2": {"reveal_from": 2}}, {"1": {"unknown_field": 0}}):
            spec["visibility"] = schedule
            with self.assertRaises(ValueError):
                self.rows()
        with self.assertRaises(ValueError):
            trial_report.visual_check(dict(status="occluded", occluded=1, hidden=1,
                                           components=[dict(peak=0), dict(peak=255)]),
                                      {"occluded": 1}, {})
