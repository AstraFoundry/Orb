package models

import "testing"

func TestHearingAndKokoroResolveFromWorkspace(t *testing.T) {
	h, err := Hearing()
	if err != nil {
		t.Fatal(err)
	}
	if h.Encoder == "" || h.Decoder == "" || h.Tokens == "" || h.Silero == "" {
		t.Fatalf("hearing paths incomplete: %+v", h)
	}
	k, err := Kokoro()
	if err != nil {
		t.Fatal(err)
	}
	if k.Model == "" || k.Voices == "" || k.RuleFsts == "" {
		t.Fatalf("kokoro paths incomplete: %+v", k)
	}
}
