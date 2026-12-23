package runtime

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"orb.local/core/protocol"
	"orb.local/core/realtime"
)

type testComputer struct{ calls []protocol.ComputerStep }

func (h *testComputer) Action(_ context.Context, _ string, arg any) (json.RawMessage, error) {
	p := arg.(protocol.ComputerStep)
	h.calls = append(h.calls, p)
	if p.Op == "observe" {
		return json.RawMessage(`{"frame":"local-only","status":"observed","items":[{"id":1}]}`), nil
	}
	return json.RawMessage(`{"status":"declined"}`), nil
}

func TestComputerBindsObservedFrameToUserTurn(t *testing.T) {
	host := &testComputer{}
	tool := computerSteps(host)
	call := func(user bool, id uint64, op string) {
		ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: id, User: user})
		result, err := tool.Run(ctx, json.RawMessage(`{"op":"`+op+`","frame":"forged"}`))
		b, _ := json.Marshal(result)
		if err != nil || strings.Contains(string(b), "local-only") {
			t.Fatalf("bad output %s %v", b, err)
		}
	}
	call(false, 1, "observe")
	call(true, 1, "click")
	call(true, 1, "observe")
	call(true, 2, "click")
	call(true, 2, "observe")
	call(true, 2, "click")
	call(true, 2, "observe")
	if len(host.calls) != 3 || host.calls[0].Frame != "" || host.calls[2].Frame != "local-only" {
		t.Fatalf("unexpected calls %+v", host.calls)
	}
}

type noVisibleChange struct{ clicks int }

func (h *noVisibleChange) Action(_ context.Context, _ string, arg any) (json.RawMessage, error) {
	p := arg.(protocol.ComputerStep)
	if p.Op == "click" {
		h.clicks++
		return json.RawMessage(`{"frame":"next","status":"input_delivered but no visible change","app":"Editor","items":[{"id":1,"label":"Apply"}]}`), nil
	}
	if p.Query == "Other" {
		return json.RawMessage(`{"frame":"different","status":"observed","app":"Editor","items":[{"id":1,"label":"Other"}]}`), nil
	}
	return json.RawMessage(`{"frame":"view","status":"observed","app":"Editor","items":[{"id":1,"label":"Apply"}]}`), nil
}

func TestDoNotRepeatUnverifiedClick(t *testing.T) {
	host := &noVisibleChange{}
	tool := computerSteps(host)
	ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true})
	run := func(raw string) {
		if _, err := tool.Run(ctx, json.RawMessage(raw)); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		run(`{"op":"observe"}`)
		run(`{"op":"click","target":1}`)
	}
	if host.clicks != 1 {
		t.Fatal("duplicate dispatch")
	}
	run(`{"op":"observe","query":"Other"}`)
	run(`{"op":"click","target":1}`)
	if host.clicks != 2 {
		t.Fatal("blocked a different item with same ordinal")
	}
}

type pointingHost struct{ marks int }

func (h *pointingHost) Action(_ context.Context, _ string, arg any) (json.RawMessage, error) {
	if arg.(protocol.ComputerStep).Op == "observe" {
		return json.RawMessage(`{"status":"observed","items":[{"id":1,"label":"Button"}],"frame":"first"}`), nil
	}
	h.marks++
	return json.RawMessage(`{"status":"highlighted","items":[{"id":1}],"frame":"later"}`), nil
}

func TestConsecutiveIdenticalMarksReuseReceipt(t *testing.T) {
	h := &pointingHost{}
	tool := computerSteps(h)
	for id := uint64(1); id <= 2; id++ {
		ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: id, User: true})
		for _, raw := range []string{`{"op":"observe"}`, `{"op":"circle","target":1}`, `{"op":"circle","target":1}`, `{"op":"arrow","target":1}`} {
			if _, err := tool.Run(ctx, json.RawMessage(raw)); err != nil {
				t.Fatal(err)
			}
		}
		if h.marks != int(id)*2 {
			t.Fatal("duplicate or missing drawing", h.marks)
		}
	}
}

type settingsHost struct{ index int }

func (h *settingsHost) Action(_ context.Context, _ string, arg any) (json.RawMessage, error) {
	h.index++
	if h.index == 2 {
		return json.RawMessage(`{"surface":10,"frame":"local","dialog":true,"status":"input_delivered","items":[{"id":1,"label":"Confirm"}]}`), nil
	}
	if h.index == 3 {
		return json.RawMessage(`{"surface":9,"frame":"local","status":"input_delivered","items":[{"id":1,"label":"Options"}]}`), nil
	}
	return json.RawMessage(`{"surface":9,"frame":"local","status":"observed","items":[{"id":1,"label":"Options"}]}`), nil
}

func TestReturningFromDialogDoesNotReplayOpeningClick(t *testing.T) {
	host := &settingsHost{}
	tool := computerSteps(host)
	run := func(id uint64, args string) string {
		ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: id, User: true})
		out, err := tool.Run(ctx, json.RawMessage(args))
		data, _ := json.Marshal(out)
		if err != nil || strings.Contains(string(data), "surface") || strings.Contains(string(data), "local") {
			t.Fatalf("private binding exposed: %s %v", data, err)
		}
		return string(data)
	}
	const observe = `{"op":"observe"}`
	const click = `{"op":"click","target":1}`
	run(1, observe)
	if !strings.Contains(run(1, click), `"previous_target":"Options"`) {
		t.Fatal("missing input receipt")
	}
	run(1, click)
	run(1, observe)
	if !strings.Contains(run(1, click), "No repeat click") || host.index != 4 {
		t.Fatal("reopened a dialog on old authority")
	}
	run(2, observe)
	run(2, click)
	if host.index != 6 {
		t.Fatal("lost fresh authorization")
	}
}

func TestExplicitGuidanceRejectsProviderInputAndCapture(t *testing.T) {
	h := &testComputer{}
	handler := computerSteps(h)
	ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true, GuidanceOnly: true})
	if _, err := handler.Run(ctx, json.RawMessage(`{"op":"observe"}`)); err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"snapshot", "record", "click", "scroll_up", "replace", "type", "drag", "key", "unknown"} {
		result, err := handler.Run(ctx, json.RawMessage(`{"op":"`+op+`","target":1}`))
		if err != nil || len(h.calls) != 1 || !strings.Contains(result.(map[string]any)["error"].(string), "Guidance only") {
			t.Fatalf("unsafe %s: %+v %v", op, result, err)
		}
	}
	if _, err := handler.Run(ctx, json.RawMessage(`{"op":"circle","target":1}`)); err != nil || len(h.calls) != 2 || h.calls[1].Frame != "local-only" {
		t.Fatal("failed to keep observation for a permitted mark")
	}
}

type labelHost struct{ got []protocol.ComputerStep }

func (h *labelHost) Action(_ context.Context, _ string, raw any) (json.RawMessage, error) {
	h.got = append(h.got, raw.(protocol.ComputerStep))
	return json.RawMessage(`{"status":"observed","frame":"current","items":[{"id":1,"label":"Preferences"}]}`), nil
}

func TestOnlyRedundantAnnotationLabelsAreDropped(t *testing.T) {
	ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true})
	for _, tc := range []struct{ op, text, want string }{
		{"highlight", "Preferences", ""},
		{"arrow", "PREFERENCES", ""},
		{"circle", "Different", "Different"},
		{"type", "Preferences", "Preferences"},
		{"note", "Preferences", "Preferences"},
		{"click", "Preferences", "Preferences"},
	} {
		host := &labelHost{}
		tool := computerSteps(host)
		if _, err := tool.Run(ctx, json.RawMessage(`{"op":"observe"}`)); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(protocol.ComputerStep{Op: tc.op, Target: 1, Text: tc.text})
		if _, err := tool.Run(ctx, b); err != nil || len(host.got) != 2 || host.got[1].Text != tc.want || host.got[1].Target != 1 {
			t.Fatalf("%s: %+v %v", tc.op, host.got, err)
		}
	}
}

type editProbe struct{ steps []protocol.ComputerStep }

func (h *editProbe) Action(_ context.Context, _ string, raw any) (json.RawMessage, error) {
	p := raw.(protocol.ComputerStep)
	h.steps = append(h.steps, p)
	switch p.Op {
	case "observe":
		return json.RawMessage(`{"frame":"view","status":"observed","items":[{"id":1,"role":"AXTextArea","label":"Body"}]}`), nil
	case "click":
		return json.RawMessage(`{"frame":"after","status":"input_delivered","items":[{"id":1,"role":"AXTextArea","label":"Body","focused":true}]}`), nil
	case "type":
		return json.RawMessage(`{"frame":"written","status":"edit_verified","items":[{"id":1,"role":"AXTextArea","label":"Body","focused":true,"value":"test"}]}`), nil
	default:
		return json.RawMessage(`{"frame":"mark","status":"highlighted","items":[{"id":1,"label":"Body"}]}`), nil
	}
}

func TestFocusErrorKeepsViewForReviewedClick(t *testing.T) {
	host := &editProbe{}
	tool := computerSteps(host)
	ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{User: true, ID: 1})
	step := func(input string) string {
		r, err := tool.Run(ctx, json.RawMessage(input))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(r)
		return string(b)
	}
	step(`{"op":"observe"}`)
	if got := step(`{"op":"type","target":1,"text":"test"}`); !strings.Contains(got, "not focused") || len(host.steps) != 1 {
		t.Fatal(got, host.steps)
	}
	step(`{"op":"click","target":1}`)
	if got := step(`{"op":"type","text":"test"}`); !strings.Contains(got, `"previous_target":"Body"`) || len(host.steps) != 3 || host.steps[1].Frame != "view" || host.steps[2].Frame != "after" {
		t.Fatal(got, host.steps)
	}
	if got := step(`{"op":"circle","target":1}`); strings.Contains(got, `"finish":true`) {
		t.Fatal("ended a task with an input", got)
	}
}

func TestEarlyMarkInCompoundRequestDoesNotFinish(t *testing.T) {
	for _, multi := range []bool{true, false} {
		tool := computerSteps(&editProbe{})
		ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{User: true, ID: 1, MultiStep: multi})
		if _, err := tool.Run(ctx, json.RawMessage(`{"op":"observe"}`)); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			r, err := tool.Run(ctx, json.RawMessage(`{"op":"highlight","target":1,"finish":true}`))
			b, _ := json.Marshal(r)
			if err != nil || strings.Contains(string(b), `"finish":true`) == multi {
				t.Fatal(err, string(b))
			}
		}
	}
}

func TestWindowCaptureNeedsSeparateCurrentRequestBeforeReview(t *testing.T) {
	for _, tc := range []struct {
		scope   realtime.DesktopConstraints
		op      string
		allowed bool
	}{
		{realtime.DesktopConstraints{}, "snapshot", false},
		{realtime.DesktopConstraints{Snapshot: "Take a screenshot."}, "record", false},
		{realtime.DesktopConstraints{Recording: "Record this window."}, "snapshot", false},
		{realtime.DesktopConstraints{Snapshot: "Take a screenshot."}, "snapshot", true},
		{realtime.DesktopConstraints{Recording: "Record the window."}, "record", true},
	} {
		h := &testComputer{}
		handler := computerSteps(h)
		ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true, Capture: tc.scope.Capture()})
		if _, err := handler.Run(ctx, json.RawMessage(`{"op":"observe"}`)); err != nil {
			t.Fatal(err)
		}
		result, err := handler.Run(ctx, json.RawMessage(`{"op":"`+tc.op+`","text":"take a screenshot and record this window"}`))
		if err != nil || (len(h.calls) == 2) != tc.allowed {
			t.Fatalf("wrong dispatch %v %v %v", tc, h.calls, err)
		}
		if !tc.allowed && !strings.Contains(result.(map[string]any)["error"].(string), "capture_not_requested") {
			t.Fatal(result)
		}
	}
}

type revisitedWindow struct{ calls []protocol.ComputerStep }

func (h *revisitedWindow) Action(_ context.Context, _ string, raw any) (json.RawMessage, error) {
	p := raw.(protocol.ComputerStep)
	h.calls = append(h.calls, p)
	switch {
	case p.Op == "stop":
		return json.RawMessage(`{"status":"stopped"}`), nil
	case p.Op == "observe":
		return json.RawMessage(`{"frame":"local","surface":8,"status":"observed","items":[{"id":1,"label":"Open"},{"id":2,"label":"Other"}]}`), nil
	case p.Op == "click":
		return json.RawMessage(`{"frame":"away","surface":8,"status":"input_delivered","items":[{"id":1,"label":"Back"}]}`), nil
	default:
		return json.RawMessage(`{"frame":"back","surface":8,"status":"input_delivered","items":[{"id":1,"label":"Open"},{"id":2,"label":"Other"}]}`), nil
	}
}

func TestComputerStopsReturningToSameView(t *testing.T) {
	for _, retry := range []bool{false, true} {
		h := &revisitedWindow{}
		tool := computerSteps(h)
		id := uint64(1)
		call := func(args, want string) {
			t.Helper()
			ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: id, User: true})
			r, err := tool.Run(ctx, json.RawMessage(args))
			b, _ := json.Marshal(r)
			if err != nil || !strings.Contains(string(b), want) || strings.Contains(string(b), "surface") || strings.Contains(string(b), "frame") {
				t.Fatalf("expected %q, got %s %v", want, b, err)
			}
		}
		const click = `{"op":"click","target":1}`
		call(`{"op":"observe"}`, "observed")
		for range 2 {
			call(click, "input_delivered")
			call(`{"op":"key","key":"escape"}`, "already tried click on 1")
		}
		call(click, "Repeat blocked")
		if retry {
			call(click, "repeated_input_limit")
			call(`{"op":"observe"}`, "No further action")
			if len(h.calls) != 5 {
				t.Fatal("repeated action reached the host")
			}
			call(`{"op":"stop"}`, "stopped")
		} else {
			call(`{"op":"click","target":2}`, "input_delivered")
			if len(h.calls) != 6 || h.calls[5].Frame != "back" || h.calls[5].Target != 2 {
				t.Fatal("alternate choice lost its original frame", h.calls)
			}
		}
		id++
		call(`{"op":"observe"}`, "observed")
		call(click, "input_delivered")
	}
}

func TestComputerProgressDistinguishesChangingPages(t *testing.T) {
	var p desktopTrail
	click := protocol.ComputerStep{Op: "click", Target: 1}
	v := viewOf("Calendar", 2, json.RawMessage(`[{"id":1}]`))
	p.observe(desktopRoute{}, v, "observed")
	for i := range 12 {
		r := p.route(click)
		if p.repeated(r) {
			t.Fatal("button advanced to a different page")
		}
		b, _ := json.Marshal([]int{i})
		p.observe(r, viewOf("Calendar", 2, b), "input_delivered")
	}
	for _, op := range []string{"scroll_up", "scroll_down", "drag", "right_click"} {
		p.observe(desktopRoute{}, v, "observed")
		move := protocol.ComputerStep{Op: op, Target: 1, To: 2}
		r := p.route(move)
		p.observe(r, v, "screen_changed")
		if p.repeated(r) {
			t.Fatal("failed preflight counted as an input")
		}
		p.observe(r, v, "input_delivered but no visible change")
		if !p.repeated(r) {
			t.Fatalf("unverified %s can be replayed", op)
		}
		if op == "drag" {
			move.To = 3
			if p.repeated(p.route(move)) {
				t.Fatal("new destination blocked")
			}
		}
		p.observe(desktopRoute{}, viewOf("Calendar", 3, json.RawMessage(`[{"id":1}]`)), "observed")
		if p.repeated(p.route(move)) {
			t.Fatal("other window blocked")
		}
	}
	for _, op := range []string{"key", "replace", "type", "circle"} {
		if p.route(protocol.ComputerStep{Op: op, Target: 1}).op != "" {
			t.Fatal(op)
		}
	}
}

func TestFocusHintRejectsReadOnlyAndReplacementInParagraphs(t *testing.T) {
	for _, target := range []int{0, 1} {
		ro := []json.RawMessage{json.RawMessage(`{"id":1,"role":"AXTextField","focused":true,"read_only":true}`)}
		paragraph := []json.RawMessage{json.RawMessage(`{"id":1,"role":"AXTextArea","focused":true,"insert_only":true}`)}
		for _, op := range []string{"type", "replace"} {
			p := protocol.ComputerStep{Op: op, Target: target}
			if _, got := fieldRejection(ro, p); !strings.Contains(got, "read-only") {
				t.Fatal(op, target, got)
			}
			if _, got := fieldRejection(paragraph, p); (got != "") != (op == "replace") {
				t.Fatal(op, target, got)
			}
		}
	}
}

func TestKeyboardOnlyAndMissingOperation(t *testing.T) {
	for _, recoverCall := range []bool{true, false} {
		host := &testComputer{}
		tool := computerSteps(host)
		ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true, KeyboardOnly: true})
		call := func(arg string) string {
			out, err := tool.Run(ctx, json.RawMessage(arg))
			if err != nil {
				t.Fatal(err)
			}
			b, _ := json.Marshal(out)
			if strings.Contains(string(b), "local-only") {
				t.Fatal("frame leaked")
			}
			return string(b)
		}
		call(`{"op":"observe"}`)
		for _, op := range []string{"click", "type", "replace", "snapshot", "circle", "drag"} {
			if !strings.Contains(call(`{"op":"`+op+`","target":1}`), "Keys only") {
				t.Fatal(op)
			}
		}
		if !strings.Contains(call(`{"key":"control_left"}`), "Missing op") {
			t.Fatal("no correction")
		}
		if !recoverCall && !strings.Contains(call(`{}`), "invalid_step_limit") {
			t.Fatal("unbounded correction")
		}
		call(`{"op":"key","key":"control_left"}`)
		if recoverCall {
			if len(host.calls) != 2 || host.calls[1].Frame != "local-only" || host.calls[1].Key != "control_left" {
				t.Fatal(host.calls)
			}
		} else if len(host.calls) != 1 {
			t.Fatal("dispatched after terminal error")
		}
	}
}

func TestMissingOpCannotExposePreviousTurn(t *testing.T) {
	host := &testComputer{}
	tool := computerSteps(host)
	for i, raw := range []string{`{"op":"observe"}`, `{}`} {
		ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: uint64(i + 1), User: true})
		out, err := tool.Run(ctx, json.RawMessage(raw))
		encoded, _ := json.Marshal(out)
		if err != nil || strings.Contains(string(encoded), `"items"`) != (i == 0) {
			t.Fatal(err, string(encoded))
		}
	}
	if len(host.calls) != 1 {
		t.Fatal(host.calls)
	}
}

type unchangedButton struct{ ops []string }

func (h *unchangedButton) Action(_ context.Context, _ string, arg any) (json.RawMessage, error) {
	p := arg.(protocol.ComputerStep)
	h.ops = append(h.ops, p.Op)
	status := "observed"
	if p.Op == "stop" {
		return json.RawMessage(`{"status":"stopped"}`), nil
	}
	if p.Op == "click" {
		status = "input_delivered but no visible change: do not claim success or repeat"
	}
	return json.RawMessage(`{"status":"` + status + `","app":"Editor","frame":"frame","items":[{"id":1,"role":"AXButton","label":"Action"},{"id":2,"role":"AXButton","label":"Other"}]}`), nil
}

func TestUnverifiedButtonAllowsOnlyReadbackOrStopUntilNextTurn(t *testing.T) {
	for _, op := range []string{`{"op":"key","key":"return"}`, `{"op":"click","target":2}`, `{"op":"type","text":"extra"}`, `{"op":"highlight","target":1}`} {
		h := &unchangedButton{}
		tool := computerSteps(h)
		run := func(id uint64, arg string) string {
			ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: id, User: true})
			res, err := tool.Run(ctx, json.RawMessage(arg))
			if err != nil {
				t.Fatal(err)
			}
			b, _ := json.Marshal(res)
			return string(b)
		}
		run(1, `{"op":"observe"}`)
		if got := run(1, `{"op":"click","target":1}`); !strings.Contains(got, `"button_unverified":true`) {
			t.Fatal(got)
		}
		run(1, `{"op":"observe","query":"Other"}`)
		if got := run(1, op); !strings.Contains(got, "button_unverified") {
			t.Fatal(got)
		}
		run(1, `{"op":"stop"}`)
		run(2, `{"op":"observe"}`)
		run(2, `{"op":"click","target":2}`)
		if got := strings.Join(h.ops, " "); got != "observe click observe stop observe click" {
			t.Fatal(op, got)
		}
	}
}

type undoHost struct{ count int }

func (h *undoHost) Action(_ context.Context, _ string, a any) (json.RawMessage, error) {
	status := "observed"
	if a.(protocol.ComputerStep).Key == "undo" {
		h.count++
		status = protocol.EditRestored
	}
	return json.Marshal(map[string]string{"frame": "local", "status": status})
}

func TestNoExtraUndoAfterEditorRestored(t *testing.T) {
	host := &undoHost{}
	tool := computerSteps(host)
	for id := uint64(1); id <= 2; id++ {
		ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{User: true, ID: id})
		for _, cmd := range []string{`{"op":"observe"}`, `{"op":"key","key":"undo"}`, `{"op":"observe"}`, `{"op":"key","key":"undo"}`} {
			if _, err := tool.Run(ctx, json.RawMessage(cmd)); err != nil {
				t.Fatal(err)
			}
		}
		if host.count != int(id) {
			t.Fatal(host.count)
		}
	}
}

func TestUnfocusedSelectionRetainsControlsWithoutInput(t *testing.T) {
	host := &editProbe{}
	tool := computerSteps(host)
	ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{User: true, ID: 1})
	run := func(input string) string {
		result, err := tool.Run(ctx, json.RawMessage(input))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(result)
		return string(b)
	}
	run(`{"op":"observe"}`)
	result := run(`{"op":"select_text","target":1,"old":"phrase"}`)
	if len(host.steps) != 1 || !strings.Contains(result, "not focused") || !strings.Contains(result, "Body") {
		t.Fatal(result)
	}
	run(`{"op":"click","target":1}`)
	if len(host.steps) != 2 || host.steps[1].Frame != "view" {
		t.Fatal(host.steps)
	}
}

func TestFocusHintCannotFillOrRepairLabels(t *testing.T) {
	for _, label := range []string{"", "Not the label", "Body"} {
		h := &editProbe{}
		tool := computerSteps(h)
		ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{User: true, ID: 1})
		if _, err := tool.Run(ctx, json.RawMessage(`{"op":"observe"}`)); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(map[string]any{"op": "type", "target": 1, "text": "sensitive", "target_label": label})
		r, err := tool.Run(ctx, raw)
		b, _ := json.Marshal(r)
		if err != nil || len(h.steps) != 1 || strings.Contains(string(b), "sensitive") ||
			strings.Contains(string(b), `"unfocused_field":{"target":1,"target_label":"Body"}`) != (label == "Body") {
			t.Fatal(label, r, err)
		}
	}
}

func TestDialogShortcutLeavesVisibleControlsUsable(t *testing.T) {
	for _, repeat := range []bool{false, true} {
		h := &settingsHost{}
		tool := computerSteps(h)
		ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true, SaveRequested: true})
		call := func(raw string) string {
			result, err := tool.Run(ctx, json.RawMessage(raw))
			if err != nil {
				t.Fatal(err)
			}
			b, _ := json.Marshal(result)
			return string(b)
		}
		const save = `{"op":"key","key":"save"}`
		const click = `{"op":"click","target":1}`
		call(`{"op":"observe"}`)
		if !strings.Contains(call(click), `"dialog":true`) {
			t.Fatal("missing dialog state")
		}
		if res := call(save); !strings.Contains(res, "Confirm") || h.index != 2 {
			t.Fatal(res, h.index)
		}
		if repeat {
			if res := call(save); !strings.Contains(res, "dialog_active") || h.index != 2 {
				t.Fatal(res, h.index)
			}
			continue
		}
		if res := call(click); strings.Contains(res, `"dialog":true`) || h.index != 3 {
			t.Fatal(res, h.index)
		}
		call(save)
		if h.index != 4 {
			t.Fatal(h.index)
		}
	}
}

func TestViewHintsDistinguishPopupAndSave(t *testing.T) {
	hints := func(raw string, closed, saveDialog bool) (string, string) {
		var items []json.RawMessage
		if err := json.Unmarshal([]byte(raw), &items); err != nil {
			t.Fatal(err)
		}
		return viewHints(items, false, closed, saveDialog)
	}
	const view = `[{"role":"AXPopUpButton","visual_only":true},{"role":"embedded","focused":true}]`
	open, save := hints(view, false, false)
	if !strings.Contains(open, "inspect") || !strings.Contains(save, "toolbar") {
		t.Fatal(open, save)
	}
	closed, save := hints(view, true, true)
	if !strings.Contains(closed, "Do not reopen") || !strings.Contains(save, "Do not send") {
		t.Fatal(closed, save)
	}
	if choice, save := hints(`[{"label":"AXPopUpButton","visual_only":true},{"role":"AXPopUpButton"},{"role":"embedded"}]`, false, false); choice != "" || save != "" {
		t.Fatal(choice, save)
	}
}

func TestGridNavigationAndEditingUseDifferentHints(t *testing.T) {
	grid := []json.RawMessage{json.RawMessage(`{"id":1,"role":"AXGrid","focused":true}`)}
	main, _ := viewHints(grid, false, false, false)
	dialog, _ := viewHints(grid, true, false, false)
	if !strings.Contains(main, "existing entry") || dialog != gridHint || !strings.Contains(main, dialog) {
		t.Fatal(main, dialog)
	}
	grid[0] = json.RawMessage(`{"id":1,"role":"AXGrid"}`)
	if hint, _ := viewHints(grid, false, false, false); hint != "" {
		t.Fatal(hint)
	}
}

func TestSelectionDoesNotMakeAFieldEmpty(t *testing.T) {
	items := []json.RawMessage{json.RawMessage(`{"id":1,"role":"AXTextArea","focused":true,"range_editable":true,"selected_text":"target"}`)}
	for _, id := range []int{0, 1} {
		if _, hint := fieldRejection(items, protocol.ComputerStep{Op: "type", Target: id, Text: "new"}); !strings.Contains(hint, "selected_text as old") {
			t.Fatal(hint)
		}
		if _, hint := fieldRejection(items, protocol.ComputerStep{Op: "replace", Target: id, Old: "target", Text: "new"}); hint != "" {
			t.Fatal(hint)
		}
	}
}

type receiptHost struct{ reply string }

func (h receiptHost) Action(_ context.Context, _ string, arg any) (json.RawMessage, error) {
	if arg.(protocol.ComputerStep).Op == "observe" {
		return json.RawMessage(`{"frame":"one","surface":7,"app":"Editor","status":"observed","items":[{"id":1,"role":"menu item","label":"Save"}]}`), nil
	}
	return json.RawMessage(h.reply), nil
}

func TestSaveReminderUsesDispatchAndSurface(t *testing.T) {
	const (
		save  = `{"op":"key","key":"save"}`
		key   = `{"op":"key","key":"right"}`
		click = `{"op":"click","target":1}`
		same  = `{"frame":"two","surface":7,"app":"Editor","status":"input_delivered but no visible change","items":[{"id":1}]}`
	)
	for _, row := range []struct {
		in, reply string
		want      bool
	}{
		{save, same, true},
		{click, same, true},
		{key, same, false},
		{save, strings.Replace(same, `"surface":7`, `"surface":8`, 1), false},
		{save, strings.Replace(same, `"Editor"`, `"Other"`, 1), false},
		{save, strings.Replace(same, `"surface":7`, `"surface":7,"dialog":true`, 1), false},
		{save, strings.Replace(same, "input_delivered", "observed", 1), false},
	} {
		tool := computerSteps(receiptHost{row.reply})
		ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{User: true, ID: 1, SaveRequested: true})
		if _, err := tool.Run(ctx, json.RawMessage(`{"op":"observe"}`)); err != nil {
			t.Fatal(err)
		}
		got, err := tool.Run(ctx, json.RawMessage(row.in))
		raw, _ := json.Marshal(got)
		if err != nil || strings.Contains(string(raw), "Save already requested") != row.want {
			t.Error(row.in, string(raw), err)
		}
	}
}

func TestLineAdviceCountsUnicodeAndDoesNotExposeValues(t *testing.T) {
	value := "private\n" + strings.Repeat("茶", 112) + "🔴abc\nend"
	if got := lineHint(value, "abc", "1234567"); got != "" {
		t.Error(got)
	}
	for _, test := range []struct{ old, text, want string }{
		{"abc", "12345678", "7 characters"},
		{"abc", "two\nlines", "single existing line"},
		{"private\n", "new", "single existing line"},
		{"茶", "new", "unique"},
		{"missing", "new", "unique"},
	} {
		if got := lineHint(value, test.old, test.text); !strings.Contains(got, test.want) || strings.Contains(got, "private") {
			t.Error(got)
		}
	}
}

type saveProbe struct{ saved int }

func (h *saveProbe) Action(_ context.Context, _ string, raw any) (json.RawMessage, error) {
	op := raw.(protocol.ComputerStep).Op
	status := "observed"
	if op == "replace" {
		status = "edit_verified"
	} else if op != "observe" {
		h.saved++
		status = "input_delivered"
	}
	return json.RawMessage(`{"surface":5,"app":"Editor","frame":"new","status":"` + status + `","items":[{"id":1,"label":"Text","role":"AXTextArea","focused":true,"value":"hello"},{"id":2,"role":"AXButton","label":"Save"}]}`), nil
}

func TestSaveAfterEditRequiresCurrentRequest(t *testing.T) {
	for _, command := range []string{`{"op":"key","key":"save"}`, `{"op":"click","target":2}`} {
		h := &saveProbe{}
		tool := computerSteps(h)
		for i, asked := range []bool{true, false, true} {
			ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{User: true, ID: uint64(i + 1), SaveRequested: asked})
			before := h.saved
			for _, raw := range []string{`{"op":"observe"}`, `{"op":"replace","target":1,"old":"hello","text":"good morning"}`, `{"op":"observe"}`, command} {
				if _, err := tool.Run(ctx, json.RawMessage(raw)); err != nil {
					t.Fatal(err)
				}
			}
			if (h.saved > before) != asked {
				t.Fatal(command, asked, h.saved)
			}
		}
	}
}

func TestFirstSaveRequiresFreshEvidenceAfterInterruption(t *testing.T) {
	for _, command := range []string{`{"op":"key","key":"save"}`, `{"op":"click","target":2}`, `{"op":"double_click","target":2}`} {
		h := &saveProbe{}
		tool := computerSteps(h)
		run := func(id uint64, requested bool, raw string) string {
			t.Helper()
			ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{User: true, ID: id, SaveRequested: requested})
			out, err := tool.Run(ctx, json.RawMessage(raw))
			if err != nil {
				t.Fatal(err)
			}
			b, _ := json.Marshal(out)
			return string(b)
		}
		const observe = `{"op":"observe"}`
		// The edit succeeded but the speaker interrupted before Save.
		run(1, true, observe)
		if got := run(1, true, `{"op":"replace","target":1,"old":"hello","text":"good morning"}`); !strings.Contains(got, "edit_verified") {
			t.Fatal(got)
		}
		run(2, false, observe)
		if got := run(2, false, command); !strings.Contains(got, "save_not_requested") || h.saved != 0 {
			t.Fatal(command, got, h.saved)
		}
		run(3, true, observe)
		if got := run(3, true, command); !strings.Contains(got, "input_delivered") || h.saved != 1 {
			t.Fatal(command, got, h.saved)
		}
	}
}

type lostCapture struct{ sent int }

func (h *lostCapture) Action(_ context.Context, _ string, arg any) (json.RawMessage, error) {
	if arg.(protocol.ComputerStep).Op == "observe" {
		return json.RawMessage(`{"frame":"frame","surface":1,"app":"Editor","status":"observed","items":[{"id":1,"label":"Text"}]}`), nil
	}
	h.sent++
	return json.RawMessage(`{}`), nil
}

func TestLostCaptureCannotBeRepeated(t *testing.T) {
	for op, scope := range map[string]realtime.DesktopConstraints{"snapshot": {Snapshot: "Take a screenshot."}, "record": {Recording: "Record the window."}} {
		h := new(lostCapture)
		tool := computerSteps(h)
		ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true, Capture: scope.Capture()})
		for i, step := range []string{"observe", op, "observe", op} {
			result, err := tool.Run(ctx, json.RawMessage(`{"op":"`+step+`"}`))
			if err != nil {
				t.Fatal(err)
			}
			if i == 1 && !strings.HasPrefix(result.(map[string]any)["error"].(string), "capture_failed:") {
				t.Fatal(result)
			}
		}
		if h.sent != 1 {
			t.Fatal("unconfirmed capture replayed", op, h.sent)
		}
	}
}
