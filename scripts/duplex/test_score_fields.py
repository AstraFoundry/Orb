import json
import re
import unittest
from pathlib import Path
from shutil import copytree
from tempfile import TemporaryDirectory
from zipfile import ZipFile

from compare_flows import cohort
from score_fields import issues, results, score, writer


class FieldTest(unittest.TestCase):
    archive = Path(__file__).resolve().parents[2] / "docs/quality/duplex/fields"

    def native_copy(self):
        tmp = TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        return copytree(self.archive / "writer", Path(tmp.name) / "writer")

    def test_archive(self):
        self.assertEqual(
            score(self.archive), json.loads((self.archive / "report.json").read_text())
        )

    def test_side_channels_cannot_flip_completion(self):
        rows = cohort(self.archive / "full")
        original = results(rows)
        self.assertEqual(original["completed"], 21)
        self.assertEqual(issues(rows)["lost_view"]["attempts"], 25)
        for r in rows.values():
            r.update(
                asr="Short version.", reply="All done.", reviews=0, proposal_issues=[]
            )
            r.pop("first_pcm", None)
        self.assertEqual(results(rows), original)
        r = rows[original["wins"][0]]
        r["done"] = False
        self.assertEqual(results(rows)["completed"], 20)

    def test_recovery_cannot_erase_the_missed_save(self):
        root = self.native_copy()
        initial = writer(root)
        for trace in root.glob("*.txt"):
            trace.write_text(
                re.sub(r"(?m) HEARD .+$", " HEARD Shorter.", trace.read_text())
            )
        self.assertEqual(writer(root), initial)
        self.assertEqual((initial["completed"], initial["recovered"]), (2, 2))
        self.assertEqual(initial["trials"]["last"]["result"], "failed")
        (root / "first.odt").unlink()
        changed = writer(root)
        self.assertEqual(
            (changed["first_attempts"], changed["completed"], changed["unresolved"]),
            (4, 1, 1),
        )

    def test_stored_content_and_metadata_matter(self):
        root = self.native_copy()
        path = root / "first.odt"
        with ZipFile(path) as z:
            meta, content = z.read("meta.xml"), z.read("content.xml")
        for metadata, body, expected in [
            (
                meta.replace(b"Spring Review", b"spring   review"),
                content + b"\n",
                "completed",
            ),
            (meta.replace(b"Budget", b"Travel"), content, "failed"),
            (meta, content.replace(b"Friday", b"Monday"), "failed"),
        ]:
            with ZipFile(path, "w") as z:
                z.writestr("meta.xml", metadata)
                z.writestr("content.xml", body)
            self.assertEqual(writer(root)["trials"]["first"]["result"], expected)
