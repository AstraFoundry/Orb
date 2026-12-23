package realtime

import (
	"strings"
	"testing"
)

func TestStageCaptionKeepsAShortReply(t *testing.T) {
	caption, note := StageCaption("The close was 354. The session is over.")
	if caption != "The close was 354. The session is over." || note != "" {
		t.Fatalf("caption %q note %q", caption, note)
	}
}

func TestStageCaptionKeepsTheFirstSentenceOfALongReply(t *testing.T) {
	text := "Prices moved. The regular close was 354. After hours it slipped."
	caption, note := StageCaption(text)
	if caption != "Prices moved." || note != text {
		t.Fatalf("caption %q note %q", caption, note)
	}
}

func TestStageCaptionSplitsChineseSentences(t *testing.T) {
	text := "收盘价是 354。盘后还在走。明天再看。"
	caption, note := StageCaption(text)
	if caption != "收盘价是 354。" || note != text {
		t.Fatalf("caption %q note %q", caption, note)
	}
}

func TestStageCaptionCutsAnUnbrokenBlock(t *testing.T) {
	text := strings.Repeat("a", stageMaxRunes+40)
	caption, note := StageCaption(text)
	if len([]rune(caption)) != stageMaxRunes || note != text {
		t.Fatalf("caption runes %d note match %v", len([]rune(caption)), note == text)
	}
}

func TestStageCaptionIgnoresBlankText(t *testing.T) {
	caption, note := StageCaption("  \n")
	if caption != "" || note != "" {
		t.Fatalf("caption %q note %q", caption, note)
	}
}

func TestStageLeadFitsUsesCurrentSpeechLimit(t *testing.T) {
	oldS, oldR := stageLimits()
	defer SetStageLimits(oldS, oldR)
	SetStageLimits(1, 5)
	if !StageLeadFits("Short") || !StageLeadFits("Hi. A much longer note.") || StageLeadFits("Unbroken") || StageLeadFits("日本語の文章です。") {
		t.Fatal("lead and stage limits disagree")
	}
}
