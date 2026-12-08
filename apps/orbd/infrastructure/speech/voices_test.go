package speech

import (
	"context"

	"orb.local/core/application"
	"testing"
)

func TestCatalogNamesThePackSpeakers(t *testing.T) {
	got := Catalog()
	if len(got) != 4 {
		t.Fatalf("%+v", got)
	}
	if got[0].ID != "zf_001" || got[0].Name != "小北" || got[0].Language != "zh-Hans" {
		t.Fatalf("%+v", got[0])
	}
	for _, id := range []string{"af_maple", "af_sol", "bf_vale"} {
		found := false
		for _, opt := range got[1:] {
			if opt.ID == id && opt.Name == id && opt.Language == "en" {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing %s in %+v", id, got)
		}
	}
}

func TestVoiceDependencyNamesWhatCanSpeak(t *testing.T) {
	zh := VoiceDependency("af_sarah", application.SimplifiedChinese, true, true)
	if zh.State != application.Ready || zh.Detail != "Kokoro · 小北" || zh.Progress != -1 {
		t.Fatalf("%+v", zh)
	}
	en := VoiceDependency("af_maple", application.English, true, false)
	if en.Detail != "Kokoro · af_maple" {
		t.Fatalf("%+v", en)
	}
	named := VoiceDependency("zf_001", application.English, true, false)
	if named.Detail != "Kokoro · 小北" {
		t.Fatalf("%+v", named)
	}
	say := VoiceDependency("af_maple", application.English, false, true)
	if say.State != application.Ready || say.Detail != "macOS say" {
		t.Fatalf("%+v", say)
	}
	none := VoiceDependency("af_maple", application.English, false, false)
	if none.State != application.NotReady || none.Detail != "" || none.Progress != -1 {
		t.Fatalf("%+v", none)
	}
}

type fakeSpeaker struct {
	text  string
	voice string
	lang  application.Language
	calls int
}

func (f *fakeSpeaker) Speak(_ context.Context, text string, lang application.Language, voice string) (<-chan []float32, error) {
	f.calls++
	f.text, f.lang, f.voice = text, lang, voice
	ch := make(chan []float32, 1)
	ch <- []float32{0.25, -0.25}
	close(ch)
	return ch, nil
}

type fakePlay struct {
	samples int
	sealed  bool
}

func (f *fakePlay) Play(samples []float32) { f.samples += len(samples) }

func (f *fakePlay) SealPlayback() func(context.Context) error {
	return func(context.Context) error {
		f.sealed = true
		return nil
	}
}

func TestPreviewSpeaksThroughTheHostPath(t *testing.T) {
	speaker := &fakeSpeaker{}
	audio := &fakePlay{}
	preview := &Preview{Speaker: speaker, Audio: audio, Sync: true}
	preview.Preview("zf_001")
	if speaker.calls != 1 || speaker.voice != "zf_001" || speaker.lang != application.SimplifiedChinese || speaker.text != previewZH {
		t.Fatalf("spoken %+v", speaker)
	}
	if audio.samples != 2 || !audio.sealed {
		t.Fatalf("played %d sealed %v", audio.samples, audio.sealed)
	}
	preview.Preview("af_maple")
	if speaker.voice != "af_maple" || speaker.lang != application.English || speaker.text != previewEN {
		t.Fatalf("spoken %+v", speaker)
	}
	calls := speaker.calls
	preview.Preview("not-a-voice")
	if speaker.calls != calls {
		t.Fatal("unknown voice was spoken")
	}
}
