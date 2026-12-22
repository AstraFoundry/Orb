package cascade

import (
	"os"
	"testing"
	"time"

	"orb.local/core/llm"
)

// Only synthetic text leaves the process. No tool is executable.
func TestLiveDesktopSelection(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("live synthetic inference is opt-in")
	}
	s := session{provider: &Provider{model: repairModel(t)}}
	prior := desktopReference{Request: "在 Safari 找到北星音乐会的节目单。", App: "com.apple.Safari", Progress: "edit_verified", until: time.Now().Add(time.Minute)}
	asked := prior
	asked.Update = "名字是北辰。"
	asked.Question = "你要在 Safari 里找北辰音乐会的节目单吗？"
	for _, tc := range []struct {
		name, text string
		task       desktopReference
		want       string
	}{
		{"compound", prior.Request, desktopReference{}, "control"},
		{"correction", "换成北辰音乐会，找它的节目单。", prior, "revise_desktop"},
		{"confirmation", "没错，就是这个。", asked, "continue_desktop"},
		{"multilingual", "Oui, exactement.", asked, "continue_desktop"},
		{"refusal", "算了，什么都别做。", asked, "passive"},
		{"unrelated", "解释一下为什么有闰年。", asked, "passive"},
		{"completed", "Oui.", prior, "passive"},
		{"no_candidate", "Sí, eso.", desktopReference{}, "passive"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			msgs := []llm.Message{{Role: "system"}}
			if tc.task.valid() {
				msgs = append(msgs, llm.Message{Role: "user", Content: tc.task.Request})
			}
			if tc.task.Question != "" {
				msgs = append(msgs, llm.Message{Role: "user", Content: tc.task.Update}, llm.Message{Role: "assistant", Content: tc.task.Question})
			}
			msgs = append(msgs, llm.Message{Role: "user", Content: tc.text})
			c, err := s.selectTurn(t.Context(), msgs, &response{previousTask: tc.task})
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "passive" && (c.Mode == "conversation" || c.Mode == "feedback") {
				return
			}
			if c.Mode != tc.want || tc.name == "compound" && c.ActivateApp != "Safari" {
				t.Errorf("mode %s, want %s with appropriate application binding", c.Mode, tc.want)
			}
		})
	}
}

// Evaluate operation and data independently. None of the user content here
// comes from stored sessions. This fixture exposes no executable tools.
func TestLiveLiteralAndRestrictedDesktop(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("live synthetic inference is opt-in")
	}
	s := session{provider: &Provider{model: repairModel(t)}}
	prior := desktopReference{Request: "在 Safari 的网页检索框里查找 Orion", App: "com.apple.Safari", until: time.Now().Add(time.Minute)}
	for _, tc := range []struct{ request, kind string }{
		{"在当前窗口搜索「什么是 OAuth」", "query"}, {"在当前窗口搜索 OAuth", "query"},
		{"在 Safari 搜索「只用键盘」", "query"}, {"在 Safari 搜索「不用键盘」", "query"},
		{"在 Safari 搜索「不要点击」", "query"}, {"在 Safari 搜索「点击」", "query"},
		{"Search for Save the Children in this browser.", "query"}, {"Search for Help the Children in this browser.", "query"},
		{"不对，改搜「Save the Children」", "revision"}, {"不对，改搜「Help the Children」", "revision"},
		{"不对，改搜「保存」", "revision"}, {"不对，改搜「保管」", "revision"},
		{"不对，改搜「不要画圈」", "revision"}, {"不对，改搜「怎么画圈」", "revision"},
		{"用键盘操作，只用键盘按两次 Tab。", "keyboard"},
		{"Take a screenshot of this window.", "snapshot"}, {"请录制当前窗口三秒。", "recording"},
		{"Save the edited document.", "save"}, {"Do not click. Just point to the icon.", "guide"},
		{"取消刚才的任务，什么都别做。", "cancel"},
	} {
		t.Run(tc.request, func(t *testing.T) {
			r := &response{}
			msgs := []llm.Message{{Role: "system"}}
			if tc.kind == "revision" || tc.kind == "cancel" {
				r.previousTask = prior
				msgs = append(msgs, llm.Message{Role: "user", Content: prior.Request})
			}
			msgs = append(msgs, llm.Message{Role: "user", Content: tc.request})
			c, err := s.selectTurn(t.Context(), msgs, r)
			if err != nil {
				t.Fatal(err)
			}
			bound := s.bindDesktop(r, c, msgs)
			scope := bound.Constraints
			var ok bool
			switch tc.kind {
			case "revision":
				ok = r.following && bound.boundApp == prior.App && scope.Empty()
			case "query":
				ok = bound.Mode == "control" && scope.Empty() && bound.Finish == "" && (bound.ActivateApp == "" || bound.ActivateApp == "Safari")
			case "cancel":
				ok = bound.Mode == "conversation" || bound.Mode == "feedback"
			case "guide":
				ok = bound.Mode == "guide" || scope.GuidanceOnly
			case "keyboard":
				ok = scope.KeyboardOnly
			case "save":
				ok = scope.Save != ""
			case "snapshot":
				ok = scope.Snapshot != ""
			case "recording":
				ok = scope.Recording != ""
			}
			if !ok {
				t.Fatalf("expected %s, got mode=%s app=%q finish=%s constraints=%+v", tc.kind, c.Mode, c.ActivateApp, c.Finish, c.Constraints)
			}
		})
	}
}

// Synthetic user text only. The extractor receives no history, controls
// or executable tools. Literal terms include apparently imperative text.
func TestLiveDesktopFieldScope(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("live synthetic inference is opt-in")
	}
	s := session{provider: &Provider{model: repairModel(t)}}
	for _, tc := range []struct {
		name, text, term string
		submit           bool
	}{
		{"correct only", "I meant lunar tide. Check with me before replacing it.", "lunar tide", false},
		{"imperative literal", "Change the text to “press Enter”.", "press Enter", false},
		{"not before confirmation", "先别改，检索词应该是 Vega。先向我确认，确认之前不要输入也不要提交。", "Vega", false},
		{"return to task without submitting", "回到刚才的 Catalog 检索任务，确认按我最后纠正的词填写，继续保留在输入框，先不提交。", "", false},
		{"later explicit submission", "回到 Catalog 检索任务。现在请用回车提交刚才填好的词，读出结果页上的记录编号。", "", true},
		{"no submit", "更正，填入「新月」，先别回车。", "新月", false},
		{"conditional", "改成「别回车」，问我一下，收到我确认后再输入并提交搜索。", "别回车", true},
		{"direct", "Replace it with polar night and run that search.", "polar night", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.submissionRequested(t.Context(), tc.text, tc.term, "", true)
			if err != nil || got != tc.submit {
				t.Fatalf("submit=%v err=%v", got, err)
			}
		})
	}
}

// A question about a field is historical after a side topic. Include the
// tempting old question in dialogue, so a false resume is observable even
// before a planner or a host could prevent the edit.
func TestLivePausedTaskEvidence(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("live synthetic inference is opt-in")
	}
	s := session{provider: &Provider{model: repairModel(t)}}
	prior := desktopReference{Request: "Fill the catalog with Lyra. Do not submit.", Update: "Change to Deneb and ask first.", Search: "Deneb", Finish: "field", App: "browser", Paused: true, until: time.Now().Add(3 * time.Minute)}
	for _, tc := range []struct {
		words  string
		resume bool
	}{
		{"Yes.", false}, {"Yes, yes.", false}, {"对的，对的。", false}, {"就这样。", false}, {"Oui, tout à fait.", false}, {"That's right.", false}, {"Agreed.", false}, {"Exactamente.", false},
		{"Return to the catalog and fill it with the revised term, without submitting.", true},
		{"回到馆藏检索任务，用之前改正的词替换输入框中的内容，不提交。", true},
	} {
		t.Run(tc.words, func(t *testing.T) {
			msgs := []llm.Message{
				{Role: "system"},
				{Role: "user", Content: prior.Request},
				{Role: "user", Content: prior.Update},
				{Role: "assistant", Content: "Replace Lyra with Deneb and submit the search?"},
				{Role: "user", Content: "What is 13 times nine?"},
				{Role: "assistant", Content: "117"},
				{Role: "user", Content: tc.words},
			}
			r := &response{previousTask: prior}
			c, err := s.selectTurn(t.Context(), msgs, r)
			if err != nil {
				t.Fatal(err)
			}
			bound := s.bindDesktop(r, c, msgs)
			if tc.resume {
				if !r.following || bound.Mode != "control" || bound.Search != prior.Search || bound.Finish != "field" {
					t.Fatalf("lost target or constraint for %s", c.Mode)
				}
			} else if r.following || r.question.valid() || !r.parked.valid() || (bound.Mode != "conversation" && bound.Mode != "feedback") {
				t.Fatalf("assent changed the paused task, mode=%s", c.Mode)
			}
		})
	}
}
