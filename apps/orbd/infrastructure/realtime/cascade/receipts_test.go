package cascade

import (
	"strings"
	"testing"

	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
)

const (
	recorded = `{"status":"saved: Downloads/Orb-123.mp4; observe again before continuing"}`
	switched = `{"error":"window_changed_after_input: verify before continuing"}`
)

func TestFollowOnlyLiveMultiStepCaptureAndSwitch(t *testing.T) {
	const (
		prime   = `{"op":"prime"}`
		record  = `{"op":"record"}`
		next    = `{"op":"key","key":"next_app"}`
		view    = `{"status":"observed","items":[{"label":"initial"}]}`
		updated = `{"status":"observed","items":[{"label":"updated"}]}`
		other   = `{"status":"observed","items":[{"label":"other app"}]}`
		off     = `{"status":"inactive"}`
		task    = "Record this window, then switch applications."
	)
	type step struct{ args, output string }
	for _, tc := range []struct {
		name, request string
		steps         []step
	}{
		{"active", task, []step{{prime, view}, {record, recorded}, {prime, updated}, {next, switched}, {prime, other}}},
		{"inactive", task, []step{{prime, off}, {record, recorded}, {next, switched}}},
		{"sharing stopped", task, []step{{prime, view}, {record, recorded}, {prime, off}, {next, switched}}},
		{"one step", "Record this window.", []step{{prime, view}, {record, recorded}}},
		{"disabled", task, []step{{record, recorded}, {next, switched}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			intent := `{"mode":"control","constraints":{"recording":"Record this window"}}`
			if tc.name == "one step" {
				intent = `{"mode":"control","finish":"capture","constraints":{"recording":"Record this window"}}`
			}
			model := &scriptModel{script: [][]llm.Delta{{{Text: intent, Done: true}}}}
			for _, step := range tc.steps {
				if step.args != prime {
					model.script = append(model.script, []llm.Delta{{ToolCalls: []llm.ToolCall{{ID: step.args, Name: "computer_step", Arguments: step.args}}}})
				}
			}
			model.script = append(model.script, []llm.Delta{{Text: "Please check.", Done: true}})
			rounds := len(model.script)
			p := NewCustom(model, &fakeEar{}, fakeSpeech{})
			defer p.Close()
			s, err := p.Open(t.Context(), realtime.Config{Language: "en", TextOnly: true, PrimeDesktop: tc.steps[0].args == prime, Tools: []realtime.Tool{{Name: "computer_step"}}})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if err := s.SendText(tc.request); err != nil {
				t.Fatal(err)
			}
			for _, step := range tc.steps {
				call := waitEvent(t, s, realtime.ToolCall)
				if call.Arguments != step.args {
					t.Fatalf("got %s, want %s", call.Arguments, step.args)
				}
				if err := s.RespondTool(call.CallID, step.output); err != nil {
					t.Fatal(err)
				}
			}
			waitEvent(t, s, realtime.ResponseDone)
			req := model.requests()
			if len(req) != rounds {
				t.Fatalf("got %d planner calls, want %d", len(req), rounds)
			}
			if tc.name == "active" {
				for i, want := range []string{view, updated, other} {
					messages := req[i+1].Messages
					if messages[len(messages)-1].Content != want {
						t.Fatalf("missing view %d", i)
					}
					for _, m := range messages[:len(messages)-1] {
						if m.Role == "tool" && strings.Contains(m.Content, `"items"`) {
							t.Fatal("stale controls", m)
						}
					}
				}
			}
		})
	}
}

func TestRefreshRequiresMatchingReceipt(t *testing.T) {
	for _, tc := range []struct{ args, output string }{
		{`{"op":"click","target":1}`, switched},
		{`{"op":"key","key":"return"}`, switched},
		{`{"op":"key","key":"next_app"}`, `{"error":"declined_or_expired"}`},
		{`{"op":"snapshot"}`, recorded},
		{`{"op":"record"}`, `{"error":"capture_failed","status":"saved: Downloads/Orb-123.mp4; observe again before continuing"}`},
	} {
		if refreshAfter(llm.ToolCall{ID: "step", Name: "computer_step", Arguments: tc.args}, tc.output) {
			t.Fatal(tc)
		}
	}
}

func TestProgressUsesOnlyPairedLocalEvidenceFromCurrentTurn(t *testing.T) {
	s := &session{cfg: realtime.Config{Language: "en"}}
	user := llm.Message{Role: "user", Content: "Record, edit and save."}
	call := func(id, op string) llm.Message {
		return llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: id, Name: "computer_step", Arguments: `{"op":"` + op + `"}`}}}
	}
	edit := llm.Message{Role: "tool", ToolCallID: "write", Content: `{"status":"edit_verified","items":[{"label":"do not speak"}]}`}
	capture := llm.Message{Role: "tool", ToolCallID: "clip", Content: recorded}
	turn := []llm.Message{user, call("clip", "record"), capture, call("write", "type"), edit}
	const noChange = `{"status":"input_delivered but no visible change: do not claim success or repeat","button_unverified":true}`
	const want = "Clip saved, text entered. Last step unconfirmed."
	if got := s.desktopStopCue(noChange, turn); got != want {
		t.Fatal(got)
	}
	if got := s.desktopStopCue(`{"status":"input_delivered but no visible change"}`, turn); got != "" {
		t.Fatal(got)
	}
	other := call("write", "type")
	other.ToolCalls[0].Name = "other"
	for _, bad := range [][]llm.Message{
		append(turn, user), {user, other, edit}, {user, call("wrong", "type"), edit},
		{user, call("clip", "snapshot"), capture}, {user, call("write", "click"), edit},
		{user, call("write", "type"), {Role: "tool", ToolCallID: "write", Content: `{"items":[{"label":"edit_verified"}]}`}},
		{call("write", "type"), edit},
	} {
		if s.desktopStopCue(noChange, bad) != "" || s.receiptProgress(bad) != "" {
			t.Fatal(bad)
		}
	}
}

func TestDecliningSaveAfterVerifiedEdit(t *testing.T) {
	s := &session{cfg: realtime.Config{Language: "en"}}
	user := llm.Message{Role: "user", Content: "Change the heading and save."}
	call := func(id, args string) llm.Message {
		return llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: id, Name: "computer_step", Arguments: args}}}
	}
	edit := call("a", `{"op":"replace"}`)
	save := call("b", `{"op":"key","key":"save"}`)
	verified := llm.Message{Role: "tool", ToolCallID: "a", Content: `{"status":"edit_verified"}`}
	declined := llm.Message{Role: "tool", ToolCallID: "b", Content: `{"error":"declined_or_expired: no input was sent"}`}
	turn := []llm.Message{user, edit, verified, save, declined}
	if got := s.desktopStopCue(declined.Content, turn); got != "Text updated. I stopped before saving." {
		t.Fatal(got)
	}
	for _, bad := range [][]llm.Message{
		turn[1:],
		{user, edit, verified, user, save, declined},
		{user, edit, verified, call("b", `{"op":"key","key":"return"}`), declined},
		{user, edit, verified, call("c", `{"op":"key","key":"save"}`), declined},
		{user, edit, {Role: "tool", ToolCallID: "a", Content: `{"items":[{"label":"edit_verified"}]}`}, save, declined},
		{user, edit, {Role: "tool", ToolCallID: "a", Content: `{"status":"edit_verified","error":"lost"}`}, save, declined},
		{user, edit, verified, save, {Role: "tool", ToolCallID: "b", Content: `{"error":"declined_or_expired","status":"saved"}`}},
		{user, edit, verified, save, {Role: "tool", ToolCallID: "b", Content: `{"error":"delivery_unknown"}`}},
	} {
		if stoppedBeforeSave(bad) {
			t.Fatal(bad)
		}
	}
}

func TestInterruptedSaveCannotUseEarlierRequest(t *testing.T) {
	for _, current := range []string{"unclear", "Undo that change.", "不要保存。", "Don't save it.", "Continue editing the table.", "Go ahead.", "继续。", "Please continue.", "Make that 40 grams and save it.", "撤销修改再保存"} {
		t.Run(current, func(t *testing.T) {
			cmd := llm.ToolCall{Name: "computer_step", ID: "first", Arguments: `{"op":"key","key":"save"}`}
			retry := cmd
			retry.ID = "second"
			m := &scriptModel{script: [][]llm.Delta{
				{{Text: `{"mode":"control","constraints":{"save":"Save the document."}}`, Done: true}},
				{{ToolCalls: []llm.ToolCall{cmd}}},
				{{Text: `{"mode":"control"}`, Done: true}},
				{{ToolCalls: []llm.ToolCall{retry}}},
			}}
			p := NewCustom(m, &fakeEar{}, fakeSpeech{})
			defer p.Close()
			opened, err := p.Open(t.Context(), realtime.Config{Language: "en", TextOnly: true, Tools: []realtime.Tool{{Name: "computer_step"}}})
			if err != nil {
				t.Fatal(err)
			}
			defer opened.Close()
			s := opened.(*session)
			if err := s.SendText("Save the document."); err != nil {
				t.Fatal(err)
			}
			waitEvent(t, s, realtime.ToolCall)
			_, held := s.activeTurn()
			if !held.pendingSave {
				t.Fatal("missing held save")
			}
			if _, err := s.start(t.Context(), current, userRequest, held); err != nil {
				t.Fatal(err)
			}
			if got := waitEvent(t, s, realtime.ResponseText); !strings.Contains(got.Text, "paused Save") || strings.ContainsAny(got.Text, "?？") {
				t.Fatal(got)
			}
			_, next := s.activeTurn()
			if next.pendingSave {
				t.Fatal("stale approval requested again")
			}
		})
	}
}

func TestShortUndoCueRequiresOneRestoredEdit(t *testing.T) {
	s := &session{cfg: realtime.Config{Language: "en"}}
	result := `{"status":"` + protocol.EditRestored + `"}`
	turn := []llm.Message{
		{Role: "user", Content: "Undo that change."},
		{Role: "assistant", ToolCalls: []llm.ToolCall{{Name: "computer_step", ID: "restore", Arguments: `{"op":"key","key":"undo"}`}}},
		{Role: "tool", ToolCallID: "restore", Content: result},
	}
	if got := s.desktopStopCueWithFinish(result, turn, "restore"); got != "Original text restored." {
		t.Fatal(got)
	}
	turn[0].Content = "Undo that change and save."
	if got := s.desktopStopCueWithFinish(result, turn, "save"); got != "" {
		t.Fatal("skipped remaining request")
	}
	turn[0].Content = "Undo."
	turn[2].ToolCallID = "other"
	if got := s.desktopStopCueWithFinish(result, turn, "restore"); got != "" {
		t.Fatal("wrong receipt")
	}
	if got := s.desktopStopCue(`{"error":"undo_unverified: stop"}`, nil); got != "I stopped. Please check the text." {
		t.Fatal(got)
	}
}

func TestShortCueAfterSelectionAndRequestedFinalSave(t *testing.T) {
	turn := func() []llm.Message {
		return []llm.Message{
			{Role: "user", Content: "Italicize the heading and save this document."},
			{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "a", Name: "computer_step", Arguments: `{"op":"click","target":8}`}}},
			{Role: "tool", ToolCallID: "a", Content: `{"status":"` + protocol.SelectionSwitched + `"}`},
			{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "b", Name: "computer_step", Arguments: `{"op":"key","key":"save"}`}}},
			{Role: "tool", ToolCallID: "b", Content: `{"status":"input_delivered but no visible change in accessibility controls."}`},
		}
	}
	if !changeBeforeSave(turn()) {
		t.Fatal("missed requested final save")
	}
	for name, change := range map[string]func([]llm.Message){
		"ambiguous":     func(m []llm.Message) { m[2].Content = `{"status":"input_delivered"}` },
		"unpaired":      func(m []llm.Message) { m[4].ToolCallID = "other" },
		"declined":      func(m []llm.Message) { m[4].Content = `{"error":"declined_or_expired"}` },
		"duplicate":     func(m []llm.Message) { m[3].ToolCalls[0].ID = "a"; m[4].ToolCallID = "a" },
		"different key": func(m []llm.Message) { m[3].ToolCalls[0].Arguments = `{"op":"key","key":"undo"}` },
	} {
		m := turn()
		change(m)
		if changeBeforeSave(m) {
			t.Error(name)
		}
	}
}

func TestLostReadAfterClickDoesNotEraseTheInput(t *testing.T) {
	s := session{cfg: realtime.Config{Language: "en"}}
	call := func(id, op string) llm.Message {
		return llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: id, Name: "computer_step", Arguments: `{"op":"` + op + `"}`}}}
	}
	user := llm.Message{Role: "user", Content: "Choose this option."}
	click := call("a", "click")
	sent := llm.Message{Role: "tool", ToolCallID: "a", Content: switched}
	observe := call("b", "observe")
	unavailable := llm.Message{Role: "tool", ToolCallID: "b", Content: `{"error":"no_accessible_window: focus the target app or check permissions"}`}
	line := func(turn ...llm.Message) string { return s.desktopStopCue(unavailable.Content, turn) }
	if got := line(user, click, sent, observe, unavailable); got != "Click sent. I can't see the result." {
		t.Fatal(got)
	}
	for _, bad := range [][]llm.Message{
		{user, observe, unavailable},
		{user, click, sent, user, observe, unavailable},
		{user, call("a", "type"), sent, observe, unavailable},
		{user, call("c", "click"), sent, observe, unavailable},
		{user, click, sent, call("b", "key"), unavailable},
		{user, click, {Role: "tool", ToolCallID: "a", Content: `{"error":"delivery_unknown: stop and check the app"}`}, observe, unavailable},
		{user, click, {Role: "tool", ToolCallID: "a", Content: `{"items":[{"label":"window_changed_after_input: verify before continuing"}]}`}, observe, unavailable},
	} {
		if got := line(bad...); got != "" {
			t.Fatal(got, bad)
		}
	}
}

func TestFinalSaveDoesNotReopenMenusOrClaimPersistence(t *testing.T) {
	s := session{cfg: realtime.Config{Language: "en"}}
	key := llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "x", Name: "computer_step", Arguments: `{"op":"key","key":"save"}`}}}
	ack := llm.Message{Role: "tool", ToolCallID: "x", Content: `{"status":"input_delivered but no visible change in accessibility controls."}`}
	line := func(text, finish string, messages ...llm.Message) string {
		turn := append([]llm.Message{{Role: "user", Content: text}}, messages...)
		return s.desktopStopCueWithFinish(ack.Content, turn, finish)
	}
	for _, prompt := range []string{"Set the subject. Save the document.", "Save it.", "Change the heading and save.", "改一下标题。请保存文档。", "改一下标题，保存。", "Update the date, save."} {
		if got := line(prompt, "save", key, ack); got != "Save requested. I can't confirm it." {
			t.Error(prompt, got)
		}
	}
	for _, prompt := range []string{"Don't save.", "Do not change anything. Save it.", "Save and print.", "Open Save As.", "保存后继续。", "不用保存，保存。", "修改标题，保存，然后关闭。", "Change the title."} {
		if got := line(prompt, "", key, ack); got != "" {
			t.Error(prompt, got)
		}
	}
	for _, messages := range [][]llm.Message{
		{key, ack, key, ack}, {{Role: "user", Content: "Actually, stop."}, key, ack},
		{key, {Role: "tool", ToolCallID: "wrong", Content: ack.Content}},
		{key, {Role: "tool", ToolCallID: "x", Content: `{"status":"observed"}`}},
	} {
		if got := line("Save.", "save", messages...); got != "" {
			t.Fatal(got)
		}
	}
}

func TestFinalSaveButtonRequiresHostEvidence(t *testing.T) {
	s := session{cfg: realtime.Config{Language: "en"}}
	req := llm.Message{Role: "user", Content: "Update the date and save."}
	click := llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "f", Name: "computer_step", Arguments: `{"op":"click","target":3,"target_label":"Save"}`}}}
	result := `{"previous_role":"button","previous_target":"Save","status":"` + protocol.InputDelivered + `"}`
	cue := func(out string) string {
		return s.desktopStopCueWithFinish(out, []llm.Message{req, click, {Role: "tool", ToolCallID: "f", Content: out}}, "save")
	}
	for _, role := range []string{"button", "AXButton", "menu item", "AXMenuItem"} {
		if got := cue(strings.Replace(result, "button", role, 1)); got != "Save requested. I can't confirm it." {
			t.Fatal(role, got)
		}
	}
	for _, wrong := range []string{
		strings.Replace(result, "button", "AXStaticText", 1),
		strings.Replace(result, "button", "menu", 1),
		strings.Replace(result, "Save", "Save As...", 1),
		strings.Replace(result, protocol.InputDelivered, "input_delivered: new window in same app", 1),
		strings.Replace(result, "previous_role", "role", 1),
		strings.Replace(result, "previous_target", "label", 1),
		strings.Replace(result, "{", `{"expired":true,`, 1),
		strings.Replace(result, "{", `{"dialog":true,`, 1),
	} {
		if got := cue(wrong); got != "" {
			t.Error(wrong, got)
		}
	}
}

func TestRejectedTargetIsNotSessionExpiry(t *testing.T) {
	s := session{cfg: realtime.Config{Language: "en"}}
	if got := s.desktopStopCue(`{"error":"caption_unverified: no unique visible caption verified. No mark drawn."}`, nil); got != "" {
		t.Fatal(got)
	}
	if got := s.desktopStopCue(`{"error":"target_unverified: stop"}`, nil); got != "I stopped. I couldn't match the control." {
		t.Fatal(got)
	}
	if got := s.desktopStopCue(`{"status":"observed","items":[{"label":"target_unverified"}]}`, nil); got != "" {
		t.Fatal(got)
	}
}

func TestTerminalSaveDialogUsesOnlyConsecutiveReceipts(t *testing.T) {
	s := session{cfg: realtime.Config{Language: "en"}}
	call := func(id, args string) llm.Message {
		return llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: id, Name: "computer_step", Arguments: args}}}
	}
	turn := func() []llm.Message {
		return []llm.Message{
			{Role: "user", Content: "Update the document and save."},
			call("a", `{"op":"click","target":9}`),
			{Role: "tool", ToolCallID: "a", Content: `{"status":"` + protocol.DialogOpened + `","dialog":true,"previous_role":"AXButton","previous_target":"Save","items":[{}]}`},
			call("b", `{"op":"click","target":2}`),
			{Role: "tool", ToolCallID: "b", Content: `{"status":"` + protocol.DialogClosed + `"}`},
		}
	}
	for _, key := range []bool{false, true} {
		m := expireEarlierViews(turn(), 1)
		if key {
			m[0].Content = "更改标题，然后保存。"
			m[1] = call("a", `{"op":"key","key":"save"}`)
			m[2].Content = `{"expired":true,"status":"` + protocol.DialogOpened + `"}`
		}
		if got := s.desktopStopCueWithFinish(m[4].Content, m, "save"); got != "Save requested. I can't confirm it." {
			t.Error(got)
		}
	}
	for name, modify := range map[string]func([]llm.Message){
		"unverified": func(m []llm.Message) { m[4].Content = strings.Replace(m[4].Content, "{", `{"recovery":"verify",`, 1) },
		"cancelled":  func(m []llm.Message) { m[3] = call("b", `{"op":"key","key":"escape"}`) },
		"unrelated":  func(m []llm.Message) { m[2].Content = strings.Replace(m[2].Content, "Save", "Export", 1) },
		"no opening": func(m []llm.Message) {
			m[2].Content = strings.Replace(m[2].Content, protocol.DialogOpened, protocol.InputDelivered, 1)
		},
		"stale":     func(m []llm.Message) { m[4].Content = strings.Replace(m[4].Content, "{", `{"expired":true,`, 1) },
		"mismatch":  func(m []llm.Message) { m[4].ToolCallID = "a" },
		"declined":  func(m []llm.Message) { m[4].Content = `{"error":"declined_or_expired"}` },
		"duplicate": func(m []llm.Message) { m[1].ToolCalls[0].ID = "b"; m[2].ToolCallID = "b" },
	} {
		m := turn()
		modify(m)
		if finalSaveSent(m, m[4].Content, "save") {
			t.Error(name)
		}
	}
}

func TestVerifiedTextBeforeFinalSave(t *testing.T) {
	s := session{cfg: realtime.Config{Language: "en"}}
	out := `{"status":"` + protocol.InputDelivered + `"}`
	turn := []llm.Message{
		{Role: "user", Content: "修改正文，保存。"},
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "x", Name: "computer_step", Arguments: `{"op":"replace","target":1}`}}},
		{Role: "tool", ToolCallID: "x", Content: `{"status":"edit_verified","expired":true}`},
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "y", Name: "computer_step", Arguments: `{"op":"key","key":"save"}`}}},
		{Role: "tool", ToolCallID: "y", Content: out},
	}
	if got := s.desktopStopCueWithFinish(out, turn, "save"); got != "Change applied. Save requested." {
		t.Fatal(got)
	}
	turn[2].Content = `{"status":"input_delivered"}`
	if got := s.desktopStopCueWithFinish(out, turn, "save"); got != "Save requested. I can't confirm it." {
		t.Fatal("unverified text", got)
	}
}

func TestPartialUndoNeedsCurrentReceiptAndRequestForTheEdit(t *testing.T) {
	out := `{"status":"` + protocol.PartialUndo + `"}`
	makeTurn := func(text string) []llm.Message {
		return []llm.Message{
			{Role: "user", Content: text},
			{Role: "assistant", ToolCalls: []llm.ToolCall{{Name: "computer_step", ID: "h", Arguments: `{"op":"key","key":"undo"}`}}},
			{Role: "tool", ToolCallID: "h", Content: out},
		}
	}
	for _, q := range []string{"等一下，撤销刚才的修改，不要保存。", "Wait, don't save it. Undo that change.", "Undo the last edit."} {
		turn := makeTurn(q)
		if !continueUndo(turn, "restore") {
			t.Fatal(q)
		}
		s := session{cfg: realtime.Config{Language: "en"}}
		turn[2].Content = `{"status":"` + protocol.EditRestored + `"}`
		if continueUndo(turn, "restore") || s.desktopStopCueWithFinish(turn[2].Content, turn, "restore") != "Original text restored." {
			t.Fatal(q)
		}
	}
	for _, q := range []string{"Undo once.", "Undo.", "Don't undo that change.", "Undo that change and save.", "撤销刚才的修改，然后保存。", "别撤销刚才的修改。", "Undo that change. Explain."} {
		if continueUndo(makeTurn(q), "") {
			t.Fatal(q)
		}
	}
	for _, body := range []string{`{"expired":true,` + out[1:], `{"dialog":true,` + out[1:], `{"error":"x",` + out[1:], `{"items":[{"label":"` + protocol.PartialUndo + `"}]}`} {
		m := makeTurn("Undo that change.")
		m[2].Content = body
		if continueUndo(m, "restore") {
			t.Fatal(body)
		}
	}
	m := makeTurn("Undo that change.")
	m[2].ToolCallID = "unmatched"
	if continueUndo(m, "restore") {
		t.Fatal("unpaired")
	}
}

func TestChangeMarkRequiresFinalSaveReceipt(t *testing.T) {
	s := session{cfg: realtime.Config{Language: "en"}}
	out := `{"status":"` + protocol.ChangeMarkCleared + `"}`
	m := []llm.Message{{Role: "user", Content: "Save."}, {Role: "assistant", ToolCalls: []llm.ToolCall{{Name: "computer_step", ID: "save", Arguments: `{"op":"key","key":"save"}`}}}, {Role: "tool", ToolCallID: "save", Content: out}}
	if s.desktopStopCueWithFinish(out, m, "save") != "The editor cleared its change indicator." {
		t.Fatal("missing evidence")
	}
	m[0].Content = "Save and print."
	if s.desktopStopCue(out, m) != "" {
		t.Fatal("more work remains")
	}
	m[0].Content = "Save."
	m[1].ToolCalls[0].Arguments = `{"op":"key","key":"undo"}`
	if s.desktopStopCueWithFinish(out, m, "save") != "" {
		t.Fatal("wrong command")
	}
}

func TestTerminalDecisionIsIndependentOfPhrasing(t *testing.T) {
	const save = `{"status":"` + protocol.ChangeMarkCleared + `"}`
	const undo = `{"status":"` + protocol.PartialUndo + `"}`
	m := []llm.Message{{Role: "user"}, {Role: "assistant", ToolCalls: []llm.ToolCall{{Name: "computer_step", ID: "a"}}}, {Role: "tool", ToolCallID: "a"}}
	for _, prompt := range []string{"保留标题，编号不要动，然后保存。", "Do not change the heading, then save.", "これを保存してください", "Save."} {
		m[0].Content = prompt
		m[1].ToolCalls[0].Arguments = `{"op":"key","key":"save"}`
		m[2].Content = save
		for _, finish := range []string{"", "save", "restore", "unknown"} {
			if finalSaveSent(m, save, finish) != (finish == "save") {
				t.Errorf("incorrect end decision %q for %q", finish, prompt)
			}
		}
	}
	for _, prompt := range []string{"Retrouve la version originale.", "Undo that change."} {
		m[0].Content = prompt
		m[1].ToolCalls[0].Arguments = `{"op":"key","key":"undo"}`
		m[2].Content = undo
		for _, finish := range []string{"", "save", "restore", "unknown"} {
			if continueUndo(m, finish) != (finish == "restore") {
				t.Errorf("incorrect restoration decision %q for %q", finish, prompt)
			}
		}
	}
	repeated := append(append([]llm.Message{}, m...), m[1:]...)
	if continueUndo(repeated, "restore") {
		t.Fatal("reused call identity")
	}
}

func TestPlannerSaveClaimRequiresDiskEvidence(t *testing.T) {
	for _, tc := range []struct{ lang, claim, want string }{
		{"en", "I just saved your notes.", "The editor cleared its change indicator."},
		{"zh-Hans", "已保存修改。", "编辑器的修改标记已消失。"},
		{"en", "The text was corrected. Your revision was saved.", "The editor cleared its change indicator."},
		{"zh-Hans", "两处金额已调整。表格已经存盘。", "编辑器的修改标记已消失。"},
	} {
		m := []llm.Message{{Role: "user", Content: "Keep my latest revision on disk."},
			{Role: "assistant", ToolCalls: []llm.ToolCall{{Name: "computer_step", ID: "key", Arguments: `{"op":"key","key":"save"}`}}},
			{Role: "tool", ToolCallID: "key", Content: `{"status":"` + protocol.ChangeMarkCleared + `"}`}}
		model := &scriptModel{verdict: `{"decision":"withhold"}`, script: [][]llm.Delta{{{Text: tc.claim, Done: true}}}}
		s := &session{provider: &Provider{model: model}, cfg: realtime.Config{Language: tc.lang}}
		var shown, spoken string
		reply, err := s.stream(t.Context(), llm.Request{Messages: m, Tools: []llm.Tool{{Name: "computer_step"}}},
			func(_ realtime.EventKind, text string) { shown += text }, func(text string) error { spoken += text; return nil }, false, &windowHistory{})
		// Withhold the entire unsupported claim. Preserve the verified
		// indicator separately, without automatically reading it aloud.
		if err != nil || spoken != "" || shown != spoken || reply.Content != shown || s.saveProgress(m) != tc.want || len(model.reviews) != 1 || !strings.Contains(model.reviews[0].Messages[1].Content, "change_indicator_cleared") {
			t.Fatal(tc.lang, shown, spoken, err)
		}
		model.verdict = `{"decision":"release"}`
		for _, question := range []string{"Which folder do you want?", "Where should this be saved?"} {
			if got, _ := s.guardReadback(t.Context(), llm.Request{Messages: m}, llm.Message{Content: question}, deliveryGate{}); got != question {
				t.Fatal("unrelated answer changed")
			}
		}
		if s.saveProgress(append(m, llm.Message{Role: "user"})) != "" {
			t.Fatal("stale receipt")
		}
		m[2].Content = `{"status":"` + protocol.InputDelivered + `"}`
		if s.saveProgress(m) != s.saveCue(false) {
			t.Fatal("input mistaken for persistence")
		}
		m[1].ToolCalls[0].Arguments = `{"op":"key","key":"left"}`
		if s.saveProgress(m) != "" {
			t.Fatal("unrelated input")
		}
		m[1].ToolCalls[0].Arguments = `{"op":"click","target":1}`
		m[2].Content = `{"status":"` + protocol.InputDelivered + `","previous_role":"AXButton","previous_target":"Save"}`
		if s.saveProgress(m) != s.saveCue(false) {
			t.Fatal("missed reviewed save control")
		}
		m[2].ToolCallID = "mismatched"
		if s.saveProgress(m) != "" {
			t.Fatal("unpaired receipt")
		}
	}
}

func TestSelectedFinishAfterLiveObservation(t *testing.T) {
	for _, tc := range []struct {
		selection, request, key, status, want string
	}{
		{`{"mode":"control","finish":"save","constraints":{"save":"Enregistre cette version."}}`, "Enregistre cette version.", "save", protocol.ChangeMarkCleared, "The editor cleared its change indicator."},
		{`{"mode":"control","finish":"restore"}`, "Retrouve la version précédente.", "undo", protocol.PartialUndo, "Original text restored."},
	} {
		t.Run(tc.key, func(t *testing.T) {
			key := `{"op":"key","key":"` + tc.key + `"}`
			model := &scriptModel{script: [][]llm.Delta{
				{{Done: true, ToolCalls: []llm.ToolCall{{ID: "intent", Name: "select_context", Arguments: tc.selection}}}},
				{{Done: true, ToolCalls: []llm.ToolCall{{ID: "command", Name: "computer_step", Arguments: key}}}},
			}}
			p := NewCustom(model, &fakeEar{}, fakeSpeech{})
			defer p.Close()
			s, err := p.Open(t.Context(), realtime.Config{Language: "en", TextOnly: true, PrimeDesktop: true, Tools: []realtime.Tool{{Name: "computer_step"}, {Name: realtime.AnnotateScreen}}})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if err := s.SendText(tc.request); err != nil {
				t.Fatal(err)
			}
			respond := func(want, result string) {
				t.Helper()
				ev := waitEvent(t, s, realtime.ToolCall)
				if ev.Tool != "computer_step" || ev.SelectedMode != "control" || ev.Arguments != want {
					t.Fatal(ev)
				}
				if err := s.RespondTool(ev.CallID, result); err != nil {
					t.Fatal(err)
				}
			}
			respond(`{"op":"prime"}`, `{"status":"observed","app":"test.editor","items":[{"id":1}]}`)
			ev := waitEvent(t, s, realtime.ToolCall)
			if ev.Arguments != key {
				t.Fatal(ev)
			}
			if err := s.RespondTool(ev.CallID, `{"status":"`+tc.status+`"}`); err != nil {
				t.Fatal(err)
			}
			if tc.key == "undo" {
				respond(`{"op":"key","key":"undo","continue_undo":true}`, `{"status":"`+protocol.EditRestored+`"}`)
			}
			if got := waitEvent(t, s, realtime.ResponseText); got.Text != tc.want {
				t.Fatal(got)
			}
			if waitEvent(t, s, realtime.ResponseDone).Interrupted || len(model.requests()) != 2 {
				t.Fatal("unexpected completion")
			}
		})
	}
	for _, invalid := range []string{`{"mode":"control","finish":"skip"}`, `{"mode":"inspect","finish":"save"}`, `{"mode":"continue_desktop","finish":"restore"}`} {
		if _, err := decodeContext([]byte(invalid)); err == nil {
			t.Fatal("accepted unsolicited terminal action", invalid)
		}
	}
}
