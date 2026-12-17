"""Regression checks against archived application runs."""

import unittest

from score_ink_voice import ROOT, evaluate


class InkVoiceEvidence(unittest.TestCase):
    def test_stop_withdraws_a_review(self):
        result = evaluate(ROOT / "voice13", {"met": True})
        self.assertTrue(result["complete"])
        self.assertEqual(result["input_attempts"], 0)
        self.assertEqual(result["ms"]["clip_to_cancel"], 422)
        self.assertIsNone(result["ms"]["onset_to_replacement"])

    def test_failed_task_with_receipt_stays_failed(self):
        result = evaluate(ROOT / "voice16", {"met": False})
        self.assertTrue(result["complete_trace"])
        self.assertFalse(result["complete"])
        self.assertIn("red", result["new_color_pixels"][-1])
        self.assertIn("green", result["new_color_pixels"][-1])

    def test_clear_is_a_render_operation(self):
        result = evaluate(ROOT / "voice24", {"met": True})
        self.assertEqual(result["input_attempts"], 0)
        self.assertNotIn("red", result["new_color_pixels"][-1])
        self.assertGreater(result["ms"]["duck_to_flush"], 0)

    def test_two_strokes_use_the_final_receipt(self):
        result = evaluate(ROOT / "voice32", {"met": True})
        self.assertEqual(result["paints"], 2)
        self.assertEqual(result["ms"]["final_transcript_to_receipt"], 2557)

    def test_expired_proposal_is_not_a_voice_interruption(self):
        result = evaluate(ROOT / "voice12", {"met": False})
        self.assertEqual(result["reviews"], 1)
        self.assertIsNone(result["ms"]["clip_to_cancel"])
        self.assertIsNone(result["ms"]["clip_end_to_receipt"])

    def test_voice_withdraws_pending_preview_before_final(self):
        result = evaluate(ROOT / "voice44", {"met": True})
        self.assertTrue(result["interrupted_preview"])
        self.assertFalse(result["late_ink_after_onset"])
        self.assertEqual(result["ms"]["onset_to_withdrawal"], 4)
        self.assertEqual(result["ms"]["correction_to_withdrawal"], 422)
        self.assertIsNone(result["ms"]["first_preview_to_commit"])
        self.assertIsNone(result["ms"]["onset_to_replacement"])
        self.assertFalse(result["new_color_pixels"][-1])

    def test_missing_preview_cannot_pass_an_interruption(self):
        result = evaluate(ROOT / "voice45", {"met": True})
        self.assertFalse(result["complete"])
        self.assertFalse(result["interrupted_preview"])
        self.assertIsNone(result["ms"]["onset_to_withdrawal"])

    def test_progress_is_not_a_second_drawing(self):
        result = evaluate(ROOT / "voice46", {"met": True})
        self.assertTrue(result["complete"])
        self.assertGreater(result["preview_paints"], 0)
        self.assertEqual(result["paints"], result["preview_paints"] + 1)
        self.assertGreater(result["ms"]["first_preview_to_commit"], 0)

    def test_intentional_switch_requires_new_focus_and_fresh_view(self):
        result = evaluate(ROOT / "voice56", {"met": True})
        self.assertTrue(result["complete"])
        self.assertEqual(result["user_switches"], 1)
        self.assertTrue(result["focus_changed_at_samples"])
        self.assertFalse(result["unexpected_focus_change"])
        self.assertEqual(result["input_attempts"], 0)
        self.assertGreater(result["ms"]["switch_to_picture"], 0)
        self.assertIn("green", result["new_color_pixels"][-1])
