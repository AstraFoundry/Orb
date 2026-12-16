import json
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory

from score_calendar import movement, score, timings

archive = Path(__file__).resolve().parents[2] / "docs/quality/duplex/calendar"


class CalendarResults(unittest.TestCase):
    def test_archive(self):
        result = score(archive)
        self.assertEqual(result, json.loads((archive / "report.json").read_text()))
        self.assertEqual(
            list(result["reschedules"].values()), ["failed"] * 2 + ["completed"] * 3
        )
        self.assertEqual(result["takeover"]["decision_to_stop_ms"], 288)
        self.assertEqual(result["turns"]["cal1"][1]["missing_images"], 1)
        self.assertEqual(result["turns"]["cal5"][0]["reviews"], 8)
        self.assertEqual(result["capture_median_ms"]["bounded"], 214.5)

    def test_identity_dates_and_unrequested_edits(self):
        initial = archive / "original.ics"
        original = (archive / "cal3.ics").read_text()
        with TemporaryDirectory() as folder:
            path = Path(folder) / "saved.ics"
            self.assertEqual(movement(initial, path, 1), "unresolved")
            for old, new in [
                ("20261217T160000", "20261216T160000"),
                ("20261217T150000", "20261217T151500"),
                ("T160000", "T170000"),
                ("DTSTART:", "DTSTART;TZID=UTC:"),
                ("review@", "copy@"),
                ("Creative", "Project"),
                ("the shader.", "the lights."),
                ("END:VEVENT", "ATTENDEE:mailto:guest@example.invalid\nEND:VEVENT"),
                ("END:VEVENT", "END:VEVENT\nBEGIN:VEVENT\nEND:VEVENT"),
                ("END:VEVENT", "BEGIN:VALARM\nEND:VALARM\nEND:VEVENT"),
                ("END:VEVENT", "UID:review@example.invalid\nEND:VEVENT"),
            ]:
                path.write_text(original.replace(old, new))
                self.assertEqual(movement(initial, path, 1), "failed", new)
            equivalent = (
                original.replace("DTSTART:", "DTSTART;VALUE=DATE-TIME:")
                .replace("the shader", "the\n  shader")
                .replace("PRODID:-//Orb//Desktop//EN", "PRODID:-//Calendar//EN")
            )
            path.write_text(equivalent)
            self.assertEqual(movement(initial, path, 1), "completed")

    def test_missing_trace_cannot_overrule_saved_state(self):
        with TemporaryDirectory() as folder:
            root = Path(folder)
            log = (archive / "cal3.txt").read_text()
            (root / "cal3.txt").write_text(log.rsplit(" PASS", 1)[0])
            with self.assertRaises(ValueError):
                timings(root, "cal3")
            self.assertEqual(
                movement(archive / "original.ics", archive / "cal3.ics", 1), "completed"
            )
