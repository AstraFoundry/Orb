package cascade

import (
	"encoding/json"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
)

// On the initial live observation, report an already satisfied setting.
// After a click, require a transition verified by the desktop host and a
// matching current control. A label alone never serves as a receipt.
func (s *session) switchCue(turn []llm.Message, initial bool) string {
	n := len(turn)
	if n < 3 || turn[0].Role != "user" || (initial && n != 3) {
		return ""
	}
	r, ok := pairedReceipt(turn[n-2], turn[n-1])
	if !ok || r.result.Error != "" {
		return ""
	}
	if initial {
		if r.step.Op != "observe" || r.result.Status != "observed" {
			return ""
		}
	} else if r.step.Op != "click" || (r.result.Status != protocol.SwitchOn && r.result.Status != protocol.SwitchOff) {
		return ""
	}
	var view struct {
		Previous string `json:"previous_target"`
		Expired  bool
		Items    []struct {
			Role, Label, Value string
			VisualOnly         bool `json:"visual_only"`
			Truncated          bool
		}
	}
	if json.Unmarshal([]byte(turn[n-1].Content), &view) != nil || view.Expired {
		return ""
	}
	desired, label := "", ""
	for _, it := range view.Items {
		if !protocol.SwitchRole(it.Role) {
			continue
		}
		want := realtime.RequestedSwitch(turn[0].Content, it.Label)
		if want == "" {
			continue
		}
		if desired != "" || it.Value != want || it.VisualOnly || it.Truncated {
			return ""
		}
		desired, label = want, it.Label
	}
	if desired == "" {
		return ""
	}
	lang := application.Language(s.cfg.Language)
	if initial {
		if desired == "on" {
			return application.Phrase(lang, "It's already on.", "已经开着了。")
		}
		return application.Phrase(lang, "It's already off.", "已经关着了。")
	}
	if view.Previous != label {
		return ""
	}
	if desired == "on" && r.result.Status == protocol.SwitchOn {
		return application.Phrase(lang, "It's on now.", "已开启。")
	}
	if desired == "off" && r.result.Status == protocol.SwitchOff {
		return application.Phrase(lang, "It's off now.", "已关闭。")
	}
	return ""
}
