package cascade

import (
	"encoding/json"

	"orb.local/core/application"
	"orb.local/core/protocol"
)

// The planner decides whether more work remains. A missing final readout
// may describe a verified transition without declaring the task complete.
func (s *session) switchProgress(r desktopReceipt, result string) string {
	if r.step.Op != "click" || r.result.Error != "" || r.result.Dialog || r.result.Expired || r.result.Recovery != "" {
		return ""
	}
	var value string
	switch r.result.Status {
	case protocol.SwitchOn:
		value = "on"
	case protocol.SwitchOff:
		value = "off"
	default:
		return ""
	}
	var view struct {
		Previous string `json:"previous_target"`
		Items    []struct {
			Role, Label, Value string
			VisualOnly         bool `json:"visual_only"`
			Truncated          bool
		}
	}
	if json.Unmarshal([]byte(result), &view) != nil || view.Previous == "" {
		return ""
	}
	found := false
	for _, it := range view.Items {
		if !protocol.SwitchRole(it.Role) || it.Label != view.Previous {
			continue
		}
		if found || it.Value != value || it.VisualOnly || it.Truncated {
			return ""
		}
		found = true
	}
	if !found {
		return ""
	}
	lang := application.Language(s.cfg.Language)
	if value == "on" {
		return application.Phrase(lang, "It's on now.", "已开启。")
	}
	return application.Phrase(lang, "It's off now.", "已关闭。")
}
