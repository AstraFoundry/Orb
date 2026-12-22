package cascade

import (
	"encoding/json"
	"strings"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/core/protocol"
)

// Only a verified local capture or the reviewed application-switch key
// requires a fresh observation without an additional planning round.
// In particular, a window change after an arbitrary click is not consent
// to automatically read the next application.
func refreshAfter(call llm.ToolCall, output string) bool {
	if call.ID == "" || call.Name != "computer_step" {
		return false
	}
	var receipt struct{ Error, Status string }
	if json.Unmarshal([]byte(output), &receipt) != nil {
		return false
	}
	if receipt.Error == "" {
		return captureReceipt(call, receipt.Status) != ""
	}
	var args struct{ Op, Key string }
	return receipt.Status == "" && receipt.Error == "window_changed_after_input: verify before continuing" &&
		json.Unmarshal([]byte(call.Arguments), &args) == nil && args.Op == "key" && args.Key == "next_app"
}

func (s *session) progressCue(messages []llm.Message) string {
	if progress := s.receiptProgress(messages); progress != "" {
		return progress
	}
	return s.unverifiedCue()
}

func currentToolTurn(messages []llm.Message) []llm.Message {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "user" {
			return messages[i:]
		}
	}
	return nil
}

func (s *session) receiptProgress(messages []llm.Message) string {
	messages = currentToolTurn(messages)
	if progress := s.verifiedProgress(messages); progress != "" {
		return progress
	}
	// Summarize a delivered physical input without inferring its effect.
	// A later read cannot certify the outcome or undo the dispatch.
	lang := application.Language(s.cfg.Language)
	for i := len(messages) - 1; i > 0 && messages[i].Role != "user"; i-- {
		r, ok := pairedReceipt(messages[i-1], messages[i])
		if !ok || r.step.Op == "observe" {
			continue
		}
		if r.result.Recovery == "verify" && r.result.Error != "" {
			return application.Phrase(lang, "The last input may have gone through. I haven't repeated it.", "上一步可能已生效，为避免重复，我没有再次操作。")
		}
		if r.result.Error == "" && strings.HasPrefix(r.result.Status, "input_delivered") {
			switch r.step.Op {
			case "click", "double_click", "right_click":
				return application.Phrase(lang, "The click went through, but the window didn’t confirm its effect.", "已发出点击，但窗口没有显示明确结果。")
			case "key":
				return application.Phrase(lang, "The keystroke went through, but the window didn’t confirm its effect.", "已发出按键，但窗口没有显示明确结果。")
			}
		}
		break
	}
	return ""
}

// Match a tool result to the one desktop command that requested it.
// Accessible labels and results from other integrations carry no authority.
type desktopReceipt struct {
	call   llm.ToolCall
	step   struct{ Op, Key string }
	result struct {
		Status, Error, Recovery string
		Dialog, Expired         bool
	}
}

// This permits describing the current view only. Neither a repeated
// search nor a forged label can serve as the host's bound readback.
func verifiedReadback(messages []llm.Message) bool {
	n := len(messages)
	if n < 4 {
		return false
	}
	action, ok := pairedReceipt(messages[n-4], messages[n-3])
	if !ok || action.step.Op == "observe" || action.result.Recovery != "verify" &&
		!(action.result.Recovery == "navigate" && action.step.Op == "key" && action.step.Key == "return") {
		return false
	}
	read, ok := pairedReceipt(messages[n-2], messages[n-1])
	return ok && read.call.ID != action.call.ID && read.step.Op == "observe" &&
		read.result.Status == "observed" && read.result.Error == "" && !read.result.Expired
}

func pairedReceipt(request, result llm.Message) (desktopReceipt, bool) {
	var r desktopReceipt
	if request.Role != "assistant" || result.Role != "tool" || len(request.ToolCalls) != 1 || result.ToolCallID == "" {
		return r, false
	}
	r.call = request.ToolCalls[0]
	ok := r.call.ID == result.ToolCallID && r.call.Name == "computer_step" &&
		json.Unmarshal([]byte(r.call.Arguments), &r.step) == nil && json.Unmarshal([]byte(result.Content), &r.result) == nil
	return r, ok
}

func (r desktopReceipt) edited() bool {
	return (r.step.Op == "type" || r.step.Op == "replace") && r.result.Status == "edit_verified" && r.result.Error == ""
}

// Only the host can attest to a partial Undo. Never infer this from an
// accessible label, a previous request, a keyboard command or a stale view.
func continueUndo(turn []llm.Message, finish string) bool {
	return undoReceipt(turn, finish, protocol.PartialUndo)
}

func undoReceipt(turn []llm.Message, finish, status string) bool {
	n := len(turn)
	if finish != "restore" || n < 3 || turn[0].Role != "user" {
		return false
	}
	last, ok := pairedReceipt(turn[n-2], turn[n-1])
	if !ok || last.step.Op != "key" || last.step.Key != "undo" ||
		last.result.Status != status || last.result.Error != "" ||
		last.result.Expired || last.result.Dialog || last.result.Recovery != "" {
		return false
	}
	for _, m := range turn[1 : n-2] {
		if m.Role == "user" || m.ToolCallID == last.call.ID {
			return false
		}
		for _, call := range m.ToolCalls {
			if call.ID == last.call.ID {
				return false
			}
		}
	}
	return true
}

// State only events the local host verified in this turn. Do not read
// screen labels, dictated text, filenames or tool messages aloud. A
// historical edit says nothing about what persisted after a later click.
func (s *session) verifiedProgress(messages []llm.Message) string {
	lang := application.Language(s.cfg.Language)
	var capture string
	var edited bool
	last := len(messages) - 1
	for last >= 0 && messages[last].Role != "user" {
		last--
	}
	if last < 0 {
		return ""
	}
	for i := len(messages) - 1; i > last; i-- {
		r, ok := pairedReceipt(messages[i-1], messages[i])
		if !ok || r.result.Error != "" {
			continue
		}
		if i == len(messages)-1 {
			if cue := s.switchProgress(r, messages[i].Content); cue != "" {
				return cue
			}
		}
		if capture == "" && captureReceipt(r.call, r.result.Status) != "" {
			capture = r.step.Op
		}
		edited = edited || r.edited()
	}
	switch {
	case capture == "record" && edited:
		return application.Phrase(lang, "Clip saved, text entered. Last step unconfirmed.", "录像已存，文字已输入，最后一步未确认。")
	case capture == "snapshot" && edited:
		return application.Phrase(lang, "Screenshot saved, text entered. Last step unconfirmed.", "截图已存，文字已输入，最后一步未确认。")
	case capture == "record":
		return application.Phrase(lang, "Clip saved. Final result unconfirmed.", "录像已存，最终结果未确认。")
	case capture == "snapshot":
		return application.Phrase(lang, "Screenshot saved. Final result unconfirmed.", "截图已存，最终结果未确认。")
	case edited:
		return application.Phrase(lang, "Text entered. Final result unconfirmed.", "已输入文字，最终结果未确认。")
	default:
		return ""
	}
}

// Keep an edit distinct from the subsequent Save command. An editor
// could autosave, so a declined command says nothing about disk state.
func stoppedBeforeSave(turn []llm.Message) bool {
	if len(turn) < 5 || turn[0].Role != "user" {
		return false
	}
	n := len(turn)
	edit, ok := pairedReceipt(turn[n-4], turn[n-3])
	if !ok || !edit.edited() {
		return false
	}
	save, ok := pairedReceipt(turn[n-2], turn[n-1])
	code, _, _ := strings.Cut(save.result.Error, ":")
	return ok && save.call.ID != edit.call.ID && save.step.Op == "key" && save.step.Key == "save" &&
		code == "declined_or_expired" && save.result.Status == ""
}

// The selected terminal action only shortens feedback after dispatch.
// Desktop review and local receipts remain independent requirements.
func finalSaveSent(turn []llm.Message, result, finish string) bool {
	n := len(turn)
	if finish != "save" || n < 3 || turn[0].Role != "user" || turn[n-1].Content != result {
		return false
	}
	last, ok := pairedReceipt(turn[n-2], turn[n-1])
	if !ok || last.result.Error != "" || last.result.Dialog || last.result.Expired || last.result.Recovery != "" {
		return false
	}
	save, index := last, n-2
	if last.result.Status == protocol.DialogClosed {
		// A terminal Save can require one confirmation click. Its
		// opening receipt survives expiry of the old controls. Never
		// pair across other actions, speech or an unrelated dialog.
		if n < 5 || last.step.Op != "click" {
			return false
		}
		index -= 2
		save, ok = pairedReceipt(turn[index], turn[index+1])
		if !ok || save.result.Error != "" || save.result.Status != protocol.DialogOpened || save.call.ID == last.call.ID {
			return false
		}
	} else if last.result.Status == protocol.ChangeMarkCleared {
		if !saveCommand(last.call) {
			return false
		}
	} else if last.result.Status != protocol.InputDelivered && !strings.HasPrefix(last.result.Status, "input_delivered but no visible change") {
		return false
	}
	if !saveCommand(save.call) && !saveControlSent(save, turn[index+1].Content) {
		return false
	}
	for _, m := range turn[1:index] {
		if m.Role == "user" || m.ToolCallID == save.call.ID || m.ToolCallID == last.call.ID {
			return false
		}
		for _, call := range m.ToolCalls {
			if call.ID == save.call.ID || call.ID == last.call.ID {
				return false
			}
		}
	}
	return true
}

// Only the reviewed control's identity from the host may qualify. Never
// infer a save from the model's proposed label or a label in the new view.
func saveControlSent(save desktopReceipt, result string) bool {
	var view struct {
		Role  string `json:"previous_role"`
		Label string `json:"previous_target"`
	}
	return save.step.Op == "click" && json.Unmarshal([]byte(result), &view) == nil &&
		protocol.SaveControl(view.Role, view.Label)
}

func (s *session) saveCue(cleared bool) string {
	lang := application.Language(s.cfg.Language)
	if cleared {
		return application.Phrase(lang, "The editor cleared its change indicator.", "编辑器的修改标记已消失。")
	}
	return application.Phrase(lang, "Save requested. I can't confirm it.", "已请求保存，结果未确认。")
}

// If a proposed report is unsupported, a paired Save receipt can
// establish the request or a change to the editor indicator only.
func (s *session) saveProgress(messages []llm.Message) string {
	n := len(messages)
	if n < 3 {
		return ""
	}
	last, ok := pairedReceipt(messages[n-2], messages[n-1])
	if !ok || last.result.Expired || last.result.Dialog || last.result.Error != "" {
		return ""
	}
	switch last.result.Status {
	case protocol.ChangeMarkCleared:
		if saveCommand(last.call) {
			return s.saveCue(true)
		}
	case protocol.InputDelivered:
		if saveCommand(last.call) || saveControlSent(last, messages[n-1].Content) {
			return s.saveCue(false)
		}
	}
	return ""
}

func changeBeforeSave(turn []llm.Message) bool {
	n := len(turn)
	if n < 5 || turn[0].Role != "user" {
		return false
	}
	edit, ok := pairedReceipt(turn[n-4], turn[n-3])
	if !ok || edit.result.Error != "" || !(edit.edited() || edit.step.Op == "click" && edit.result.Status == protocol.SelectionSwitched) {
		return false
	}
	save, ok := pairedReceipt(turn[n-2], turn[n-1])
	return ok && save.call.ID != edit.call.ID && saveCommand(save.call) && save.result.Error == "" &&
		(save.result.Status == protocol.InputDelivered || strings.HasPrefix(save.result.Status, "input_delivered but no visible change"))
}

// A read after a successful dispatch can lose the target window. Describe
// the click only. A window change alone says nothing about acceptance.
func lostViewAfterClick(turn []llm.Message) bool {
	n := len(turn)
	if n < 5 || turn[0].Role != "user" {
		return false
	}
	click, ok := pairedReceipt(turn[n-4], turn[n-3])
	if !ok || click.step.Op != "click" || click.result.Status != "" || click.result.Error != "window_changed_after_input: verify before continuing" {
		return false
	}
	read, ok := pairedReceipt(turn[n-2], turn[n-1])
	code, _, _ := strings.Cut(read.result.Error, ":")
	return ok && read.call.ID != click.call.ID && read.step.Op == "observe" && read.result.Status == "" && code == "no_accessible_window"
}
