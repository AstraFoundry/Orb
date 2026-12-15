package app

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

type feedSpeaker struct {
	application.Orb
	said []string
}

func (o *feedSpeaker) Say(s string) { o.said = append(o.said, s) }

func TestFeedEditFlow(t *testing.T) {
	a, _ := newApp(application.SimplifiedChinese, "/feed")
	speaker := &feedSpeaker{Orb: a.Store.Orb}
	a.Store.Orb = speaker
	a.Store.State.Voice.Phase = domain.VoiceOff
	a.Store.State.Conversation = nil
	tt := ui.NewTesterWith(a.View, 1240, 800, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	frame := func() { tt.Frame(); tt.Advance(time.Millisecond * 200); tt.Frame() }
	frame()
	a.home.Composer.Draft = "prior unsent message"
	if err := tt.Click(a.Store.Copy().Text("reader.edit")); err != nil {
		t.Fatal(err)
	}
	frame()
	prefix := a.Store.Copy().Text("reader.editPrompt")
	if a.Router.Path() != "/" || a.home.Composer.Draft != prefix || len(speaker.said) != 0 {
		t.Fatalf("bad handoff: %s %q", a.Router.Path(), a.home.Composer.Draft)
	}
	captureFeed(t, tt, "app-feed-edit.png")
	tt.Type("astronomy")
	frame()
	if a.home.Composer.Draft != prefix+"astronomy" {
		t.Fatalf("not focused at end: %q", a.home.Composer.Draft)
	}
	tt.Key(0, ui.KeyEnter)
	frame()
	if len(speaker.said) != 1 || speaker.said[0] != prefix+"astronomy" || a.home.Composer.Draft != "prior unsent message" {
		t.Fatalf("lost draft or wrong submission: %v %q", speaker.said, a.home.Composer.Draft)
	}
	a.EditFeed("more on astronomy")
	frame()
	tt.Key(0, ui.KeyEscape)
	frame()
	if len(speaker.said) != 1 || a.home.Composer.Draft != "prior unsent message" {
		t.Fatal("cancel sent or lost a draft")
	}
	provider := a.Store.Surfaces.(runtime.ReaderProvider)
	before, err := provider.Stories("for-you", "")
	if err != nil {
		t.Fatal(err)
	}
	page := a.Store.Page()
	call := domain.PageToolCall{Name: "propose_feed_preferences", Version: page.Version, Args: json.RawMessage(`{"changes":[{"kind":"focus","value":"astronomy","days":14}]}`)}
	if res := a.Store.RunPageTool(call); !res.OK || a.Store.FeedProposal == nil {
		t.Fatalf("no preview: %+v", res)
	}
	frame()
	unchanged, err := provider.Stories("for-you", "")
	if err != nil || unchanged.Profile.Revision != before.Profile.Revision {
		t.Fatal("proposal wrote before review")
	}
	dispatch := make(chan func(), 8)
	a.Store.Dispatch = func(f func()) { dispatch <- f }
	if err := tt.Click(a.Store.Copy().Text("reader.applyFeed")); err != nil {
		t.Fatal(err)
	}
	select {
	case f := <-dispatch:
		f()
	case <-time.After(3 * time.Second):
		t.Fatal("no receipt")
	}
	updated, err := provider.Stories("for-you", "")
	if err != nil || updated.Profile.Revision != before.Profile.Revision+1 || updated.Profile.Instructions == "" || a.Store.FeedProposal != nil {
		t.Fatal("approved change not saved")
	}
}

// A voice request may start with no focused editor. Keep its actions visible
// even in the minimum window, and handle Escape without sending a turn.
func TestFeedReviewFlow(t *testing.T) {
	for _, tc := range []struct {
		name           string
		width, height  int
		language       application.Language
		dark, multiple bool
	}{
		{"compact", 1240, 800, application.SimplifiedChinese, false, false},
		{"narrow", 960, 620, application.English, true, false},
		{"multiple", 960, 620, application.English, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newApp(tc.language, "/")
			a.Store.State.Voice.Phase = domain.VoiceOff
			a.Store.State.Conversation = nil
			cat := a.Store.Copy()
			args := json.RawMessage(`{"changes":[{"kind":"focus","value":"Astronomy","days":14}]}`)
			if tc.multiple {
				args = json.RawMessage(`{"replace":true,"changes":[{"kind":"focus","value":"Astronomy"},{"kind":"less","value":"Sports"},{"kind":"style","value":"Identify the key finding before summarizing the limitations of the study."},{"kind":"depth","value":"Brief"}]}`)
			}
			if _, err := a.Store.FeedPreferenceAction().Run(args); err != nil {
				t.Fatal(err)
			}
			tt := ui.NewTesterWith(a.View, tc.width, tc.height, ui.TesterOptions{Dark: tc.dark, Preferences: ui.Preferences{ReduceMotion: true}})
			tt.Frame()
			tt.Frame()
			cancel, ok := tt.Find(cat.Text("reader.cancel"))
			apply, found := tt.Find(cat.Text("reader.applyFeed"))
			if !ok || !found || cancel.X+cancel.W > apply.X || cancel.Y != apply.Y || apply.H < 40 || apply.Y+apply.H > float32(tc.height)-70 || apply.X+apply.W > float32(tc.width)-theme.FeedWidth {
				t.Fatalf("review actions out of position: cancel=%+v apply=%+v", cancel, apply)
			}
			captureFeed(t, tt, "app-feed-review-"+tc.name+".png")
			if tc.multiple {
				if err := tt.Click(cat.Text("reader.cancel")); err != nil {
					t.Fatal(err)
				}
			} else {
				tt.Key(0, ui.KeyEscape)
			}
			tt.Frame()
			if a.Store.FeedProposal != nil {
				t.Fatal("review was not dismissed")
			}
		})
	}
}

func captureFeed(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if dir := os.Getenv("ORB_SNAPSHOT"); dir != "" {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
}
