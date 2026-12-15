"""Offline checks for the calendar study. No provider or credential needed."""
import json
from pathlib import Path
import tempfile
import unittest

import retention


class DailyStudyTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.out = Path(temp.name) / "study"

    def test_spacing_and_completion(self):
        for index, prompt in enumerate(retention.VISITS, 1):
            now = index * 86400
            self.assertEqual(retention.daily_visit(self.out, "a", now), [(index, prompt)])
            marker = self.out / "daily.json"
            study = json.loads(marker.read_text())
            study["completed"].append(now)
            marker.write_text(json.dumps(study))
            if index < len(retention.VISITS):
                with self.assertRaises(SystemExit):
                    retention.daily_visit(self.out, "a", now + 86399)
        self.assertEqual(retention.daily_visit(self.out, "a", now + 86400), [])

    def test_changed_binary_and_partial_run(self):
        retention.daily_visit(self.out, "a", 0)
        with self.assertRaises(SystemExit):
            retention.daily_visit(self.out, "b", 0)
        (self.out / "visit-1").mkdir()
        with self.assertRaises(SystemExit):
            retention.daily_visit(self.out, "a", 0)

    def test_existing_unrelated_directory(self):
        self.out.mkdir()
        with self.assertRaises(SystemExit):
            retention.daily_visit(self.out, "a", 0)
