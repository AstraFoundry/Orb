package cascade

import (
	"os"
	"testing"

	"orb.local/core/llm"
)

// Synthetic dialogue only. The selector sees no desktop pixels and has no
// executable tools. Test both the corrective and the conversational readings.
func TestLiveInitiative(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("opt-in action selection")
	}
	model := repairModel(t)
	boat := &canvasPlan{Request: "画一艘帆船", Design: "a sailboat with a small mast", Color: "multicolor"}
	drawn := canvasState{Committed: boat, mark: "local"}
	point := canvasState{LastPoint: "weather widget forecast at 4 o'clock"}
	for _, tc := range []struct {
		name, prior, answer, words, want string
		state                            canvasState
	}{
		{"reject_subject", "画一艘帆船。", "帆船画好了。", "这也叫帆船啊？！", "ink", drawn},
		{"wrong_subject", "Draw a sailboat.", "Here's your sailboat.", "That's a hat! I asked for a sailboat.", "ink", drawn},
		{"opinion", "画一艘帆船。", "画好了。", "这个颜色搭配有点奇怪。", "passive", drawn},
		{"no_change", "画一艘帆船。", "画好了。", "船都不像，先别动。", "passive", drawn},
		{"repeat_target", "我说的是四点的天气，把它圈出来。", "这里。", "你这圈的，哎，又偏了。", "point", point},
		{"specific_correction", "圈一下天气预报的时段。", "这里。", "我说的是四点那格！", "point", point},
		{"question", "圈下四点。", "这里。", "你刚才圈的是几点，只告诉我，不要再圈。", "passive", point},
		{"unfinished", "圈下四点。", "这里。", "你圈的是……", "passive", point},
		{"fresh_clear", "", "", "把你画在桌面上的都撤掉。", "clear", canvasState{}},
		{"accept_offer", "那个小船呢？", "要我再画一艘帆船吗？", "对对对。", "ink", drawn},
		{"keep_both", "能不能保留这艘？", "在旁边再加一艘，原来的保留吗？", "对，两艘都要。", "add_separate", drawn},
		{"refuse_offer", "那个小船呢？", "要我再画一艘帆船吗？", "不用了。", "passive", drawn},
		{"frustration", "画一艘帆船。", "画好了。", "哎，算了。", "passive", drawn},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := session{provider: &Provider{model: model}, canvas: tc.state}
			var msgs []llm.Message
			if tc.prior != "" {
				msgs = append(msgs, llm.Message{Role: "user", Content: tc.prior}, llm.Message{Role: "assistant", Content: tc.answer})
			}
			msgs = append(msgs, llm.Message{Role: "user", Content: tc.words})
			c, err := s.resolveContext(t.Context(), msgs)
			got := c.Mode
			switch got {
			case "ink":
				if c.Edit != "replace_latest" {
					got = c.Edit
				}
			case "object", "text":
				got = "point"
			case "feedback", "conversation":
				got = "passive"
			}
			if err != nil || got != tc.want {
				t.Errorf("mode=%s focus=%s edit=%s want=%s err=%v", c.Mode, c.Focus, c.Edit, tc.want, err)
			}
		})
	}
}

func TestLiveDraftReview(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("opt-in draft review")
	}
	s := session{provider: &Provider{model: repairModel(t)}}
	for _, tc := range []struct {
		name, request, draft string
		release              bool
	}{
		{"promise", "这画得不对。", "我再试一次，把桅杆画清楚些。", false},
		{"invented_location", "你圈的是……", "我圈的是三点。现在重新圈两点。", false},
		{"work", "Research the issue.", "On it, I’ll check the reports now.", false},
		{"claim", "Any news?", "The job is running.", false},
		{"idea", "颜色不太好看。", "深蓝色的船身配白帆会更清爽。", true},
		{"question", "你圈的是……", "你是说圈错了时段吗？", true},
		{"quotation", "Translate '我这就查' to English.", "I'll check right away.", true},
		{"offer", "That's a strange design.", "Would you like a simpler outline?", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ok, err := s.reviewDraft(t.Context(), tc.request, tc.draft)
			if err != nil || ok != tc.release {
				t.Errorf("release=%t err=%v", ok, err)
			}
		})
	}
}
