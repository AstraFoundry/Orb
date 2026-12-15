package goals

import (
	"encoding/json"
	"os"
	"testing"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/surface"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/runtime/preview"
	"orb.local/desktop/ui/shared/theme"
)

// TestDumpShellFixture writes what the bridge would hand the web shell for
// the preview data, one file per language, so the shell can be checked in a
// browser against a mock bridge. It runs only with ORB_SHELL_FIXTURE set to
// the output directory.
func TestDumpShellFixture(t *testing.T) {
	dir := os.Getenv("ORB_SHELL_FIXTURE")
	if dir == "" {
		t.Skip("set ORB_SHELL_FIXTURE to dump the shell fixture")
	}
	for _, lang := range []application.Language{application.English, application.SimplifiedChinese} {
		orb := preview.New(lang, false)
		orb.Static = true
		store := runtime.New(orb)
		store.Surfaces = orb.Surfaces()
		if err := store.SyncSurfaces(); err != nil {
			t.Fatal(err)
		}
		out := map[string]any{"feed": FeedOf(store), "context": ContextOf(store)}
		details := map[string]runtime.SurfaceDetail{}
		for _, g := range store.Goals() {
			if d, err := orb.Surfaces().GetDetail(surface.Goal, string(g.ID)); err == nil {
				details["goal:"+string(g.ID)] = d
			}
		}
		for _, p := range store.PrioritizedPosts() {
			if d, err := orb.Surfaces().GetDetail(surface.Post, p.ID); err == nil {
				details["post:"+p.ID] = d
			}
		}
		out["details"] = details
		out["reader"] = store.Reader.Page
		out["labels"] = copy.ProductLabels(string(lang), "reader")
		out["boardLabels"] = copy.ProductLabels(string(lang), "work")
		for _, st := range store.Reader.Page.Stories {
			d, err := orb.Surfaces().GetDetail(surface.Post, st.ID)
			if err != nil {
				t.Fatal(err)
			}
			details["post:"+st.ID] = d
		}
		sessions := map[domain.SessionID]ShellSession{}
		for _, s := range store.State.Sessions {
			if info, ok := SessionInfo(store, s.ID); ok {
				sessions[s.ID] = info.WithTimeline(orb.Timeline(s.ID))
			}
		}
		out["sessions"] = sessions
		out["light"], out["dark"] = theme.For(false).CSS(), theme.For(true).CSS()
		data, err := json.MarshalIndent(out, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dir+"/"+string(lang)+".json", data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
