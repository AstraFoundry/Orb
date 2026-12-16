import tempfile
import unittest
from pathlib import Path

from audit_transfer import audit


class AuditTest(unittest.TestCase):
    def test_identifies_recognized_numbers_and_chinese_across_punctuation(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            source = root / "apps/orbd/internal/runtime"
            source.mkdir(parents=True)
            (source / "tool.go").write_text(
                'Use "move-left".\nChange row 41\n切换到新窗口\n'
            )
            (source / "tool_test.go").write_text("change row forty one")
            evidence = root / "docs/quality/duplex/transfer"
            evidence.mkdir(parents=True)
            (evidence / "all.jsonl").write_text('{"task":"move-left"}\n')
            (evidence / "run.txt").write_text(
                "PROMPT voice Change row forty one\n574 HEARD Change row 41\n891 PROMPT voice 切换到，新窗口。\n"
            )
            marks = evidence.parent / "unseen/marks"
            marks.mkdir(parents=True)
            (marks / "holdout.json").write_text('[{"caption":"ROW"}]')
            data = audit(root)
            self.assertEqual(
                data["caption_matches"]["ROW"],
                ["apps/orbd/internal/runtime/tool.go:2"],
            )
            self.assertEqual(
                data["quoted_task_ids"]["move-left"],
                ["apps/orbd/internal/runtime/tool.go:1"],
            )
            self.assertEqual(
                set(data["overlap"]), {"change row 41", "切 换 到 新 窗 口"}
            )
            self.assertEqual(data["source_files"], 1)
            (evidence / "run.txt").unlink()
            with self.assertRaises(ValueError):
                audit(root)
