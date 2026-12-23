package cascade

import (
	"os"
	"strings"
	"testing"
	"time"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// A controlled diagnostic independent of how often live planning fails.
// Only the preceding outcome is seeded. Selection, answer, review and
// possible rewrite all use real inference. No display is connected.
func TestLiveVetoFollowUp(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("opt-in synthetic task evidence diagnostic")
	}
	for _, tc := range []struct{ name, lang, request, reply, question, from, to, issue string }{
		{"direction", "zh-Hans", "请帮下一辆货车选个位置。", "没能完成这一步。", "为什么？说一下刚才提议的起点和终点。", "c2", "b2", wrongDirection},
		{"distance", "en", "Pick the next stop for this courier.", "I couldn't complete that step.", "How come? Include the rejected origin and destination.", "f1", "f6", wrongDistance},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shared := new(DesktopContinuation)
			p := NewCustom(repairModel(t), new(fakeEar), fakeSpeech{})
			defer p.Close()
			p.Continuation = shared
			prev := &response{input: tc.request, mode: "ink"}
			shared.take(prev)
			s := session{provider: p}
			s.rememberAttempt(prev, taskAttempt{Request: tc.request, Operation: "edit_object", Stage: "planning", Status: "failed", Cause: tc.issue, Detail: editIssueDetail(tc.issue), Rejected: &rejectedTravel{tc.from, tc.to, tc.issue}})
			shared.publish(prev, []llm.Message{{Role: "user", Content: tc.request}, {Role: "assistant", Content: tc.reply}}, false)
			ss, err := p.Open(t.Context(), realtime.Config{TextOnly: true, Language: tc.lang, Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
			if err != nil {
				t.Fatal(err)
			}
			defer ss.Close()
			if err := ss.SendText(tc.question); err != nil {
				t.Fatal(err)
			}
			limit := time.NewTimer(35 * time.Second)
			defer limit.Stop()
			var caption strings.Builder
			for {
				select {
				case ev, ok := <-ss.Events():
					if !ok {
						t.Fatal("closed event stream")
					}
					switch ev.Kind {
					case realtime.ToolCall:
						t.Fatal("explanation attempted an action")
					case realtime.Error:
						t.Fatal(ev.Text)
					case realtime.ResponseText:
						caption.WriteString(ev.Text)
					case realtime.ResponseDone:
						t.Logf("seeded %s veto %s to %s, reply %q", tc.issue, tc.from, tc.to, caption.String())
						line := strings.ToLower(caption.String())
						if ev.Interrupted || strings.Contains(line, tc.issue) || !strings.Contains(line, tc.from) || !strings.Contains(line, tc.to) {
							t.Fatal("missing rejected endpoints or exposed internal verdict")
						}
						return
					}
				case <-limit.C:
					t.Fatal("incomplete response")
				}
			}
		})
	}
}
