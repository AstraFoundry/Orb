package realtime

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"orb.local/core/task"
)

func TestScreenFollowUpCannotSpawnFromProvider(t *testing.T) {
	voice, box := newVoice(), &taskBox{}
	look := ToolHandler{Tool: Tool{Name: "look_at_screen"}, Run: func(context.Context, json.RawMessage) (any, error) { return "A visible panel", nil }}
	r := openTest(t, voice, box, RuntimeOptions{Owner: "owner", OptionalTools: map[string]ToolHandler{"look_at_screen": look}})
	send := func(id, text, name, args string) string {
		requireOK(t, r.SendText(text))
		s := voice.Session
		s.events <- Event{Kind: ResponseStarted, ResponseID: id}
		s.events <- Event{Kind: ToolCall, ResponseID: id, CallID: id, Tool: name, Arguments: args}
		output := readValue(t, s.reply)
		s.events <- Event{Kind: ResponseDone, ResponseID: id}
		kind(t, r, ResponseDone)
		return output
	}
	if got := send("a", "Look at my screen", "look_at_screen", `{"mode":"screen","request":"Look at my screen","action":{}}`); !strings.Contains(got, "visible panel") {
		t.Fatal(got)
	}
	if got := send("b", "你能看一下他的diff吗？", ToolSpawnThinking, `{"mode":"screen","request":"看一下","action":{"objective":"read the diff"}}`); !strings.Contains(got, "error") || len(box.List()) != 0 {
		t.Fatal(got)
	}
	if got := send("c", "Ask Codex to review the code", ToolSpawnThinking, `{"mode":"work","request":"review the code","action":{"objective":"read the diff"}}`); !strings.Contains(got, "accepted") || len(box.List()) != 1 {
		t.Fatal(got)
	}
}

func TestInterruptedPermissionStaysPendingWithoutSpeechRetry(t *testing.T) {
	p := newVoice()
	box := &taskBox{tasks: []task.Task{{ID: "one", Owner: "owner", ConversationID: "here", State: task.Running, Permission: &task.Permission{ID: "p", Title: "Capture?"}}}}
	r := openTest(t, p, box, RuntimeOptions{Owner: "owner", ConversationID: "here"})
	deliveryState(t, r, DeliveryAccepted)
	readValue(t, p.Session.spoken)
	p.Session.events <- Event{Kind: SpeechStarted}
	dropped := deliveryState(t, r, DeliveryDropped)
	if dropped.DeliveryID != "permission:one:p" || box.List()[0].Permission == nil {
		t.Fatal(dropped)
	}
}

func TestVoiceHandoffRequiresFinalWords(t *testing.T) {
	for _, name := range []string{ToolSpawnThinking, ToolUpdateTask, ToolCancelTask, "look_at_screen", "computer_step", AnnotateScreen} {
		r := &Runtime{options: RuntimeOptions{OptionalTools: map[string]ToolHandler{
			name: {Run: func(context.Context, json.RawMessage) (any, error) {
				t.Fatal("dispatched without final words")
				return nil, nil
			}},
		}}}
		if _, err := r.executeTool(t.Context(), toolRequest{Event: Event{Tool: name}, origin: task.FromVoice}); err == nil {
			t.Fatal("missing final instruction")
		}
	}
}

func TestToolOutcomeUsesEnvelope(t *testing.T) {
	for raw, want := range map[string]bool{
		`{"summary":"an error message","details":{"error":true}}`: true,
		`{"ok":false}`: false, `{"success":false}`: false, `"error"`: true,
		`{"error":null}`: true, `{"error":"rejected"}`: false, `{`: false,
	} {
		if got := toolSucceeded(raw); got != want {
			t.Errorf("%s: %t", raw, got)
		}
	}
}

func TestNativeScopeRequiresConsistentCurrentUserEvidence(t *testing.T) {
	var got ToolTurn
	var passed string
	c := &conversation{Runtime: &Runtime{options: RuntimeOptions{OptionalTools: map[string]ToolHandler{
		"computer_step": {Run: func(ctx context.Context, raw json.RawMessage) (any, error) {
			got, _ = ToolTurnFrom(ctx)
			passed = string(raw)
			return true, nil
		}},
	}}}}
	send := func(raw string, ok bool) {
		t.Helper()
		passed = ""
		req := toolRequest{Event: Event{Tool: "computer_step", Arguments: raw, SelectedMode: "control", RequestedApp: "forged", ExpectedApp: "forged", Constraints: DesktopConstraints{Save: "save"}}, origin: c.origin, haveUserInput: c.userInput, currentWords: c.currentWords}
		c.bindScope(&req)
		_, err := c.executeTool(t.Context(), req)
		if ok != (err == nil) || ok != (passed != "") || !ok && req.Arguments != "" {
			t.Fatalf("unexpected native dispatch for %s, err=%v", raw, err)
		}
		if ok && (got.RequestedApp != "" || got.ExpectedApp != "" || passed != `{"op":"observe"}`) {
			t.Fatal("leaked provider metadata")
		}
	}
	c.beginInput(task.FromVoice)
	c.addUserText("Inspect this window.")
	for _, raw := range []string{
		`{"op":"click"}`, `{"mode":"control","request":"Inspect","action":{"op":"click"}}`, `{"mode":"work","request":"Inspect","action":{}}`,
		`{"mode":"control","request":"earlier action","keyboard_only":false,"save":"","snapshot":"","recording":"","action":{"op":"observe"}}`,
		`{"mode":"inspect","request":"Inspect","save":"Inspect","keyboard_only":false,"snapshot":"","recording":"","action":{"op":"observe"}}`,
		`{"mode":"inspect","mode":"control","request":"Inspect","keyboard_only":false,"save":"","snapshot":"","recording":"","action":{"op":"observe"}}`,
		`{"mode":"control","request":"Inspect","snapshot":"unrelated","keyboard_only":false,"save":"","recording":"","action":{"op":"observe"}}`,
		`{"mode":"control","request":"Inspect","keyboard_only":false,"save":"","snapshot":"","recording":"","action":null}`,
	} {
		send(raw, false)
	}
	send(`{"mode":"inspect","request":"Inspect","keyboard_only":false,"save":"","snapshot":"","recording":"","action":{"op":"observe"}}`, true)
	if !got.InspectionOnly || got.SaveRequested {
		t.Fatal("read scope lost")
	}
	send(`{"mode":"control","request":"Inspect","keyboard_only":false,"save":"","snapshot":"","recording":"","action":{"op":"observe"}}`, false)
	c.beginInput(task.FromTyped)
	c.addUserText("Save and take a snapshot.")
	send(`{"mode":"control","request":"Save","save":"Save","snapshot":"take a snapshot","keyboard_only":false,"recording":"","action":{"op":"observe"}}`, true)
	if !got.SaveRequested || !got.Capture.Matches("snapshot") || got.Capture.Matches("record") || got.InspectionOnly {
		t.Fatal("lost file operation scope")
	}
	c.beginInput(task.FromTyped)
	c.addUserText("Read the menu.")
	send(`{"mode":"control","request":"Read","save":"Save","keyboard_only":false,"snapshot":"","recording":"","action":{"op":"observe"}}`, false)
}

func TestSelectorCapabilitiesDoNotDependOnUserWords(t *testing.T) {
	for _, tc := range []struct{ mode, allowed string }{
		{"screen", "look_at_screen"}, {"inspect", "computer_step"}, {"guide", "computer_step"}, {"control", "computer_step"},
		{"ink", AnnotateScreen}, {"object", AnnotateScreen}, {"work", ToolSpawnThinking}, {"orb_page", "look_at_page"},
		{"feedback", ""}, {"conversation", ""}, {"unknown", ""},
	} {
		for _, name := range []string{"look_at_screen", "computer_step", AnnotateScreen, ToolSpawnThinking, "look_at_page"} {
			if SelectedLimits(tc.mode).Allows(name) != (name == tc.allowed) {
				t.Fatalf("wrong scope for %s / %s", tc.mode, name)
			}
		}
	}
}

func TestNativeToolLeavesPageAndPermissionContractsUntouched(t *testing.T) {
	for _, name := range []string{"look_at_page", "use_page", ToolRespondPermission, ToolTaskStatus, ToolCurrentTime, ToolRest, "recall"} {
		tool := nativeTool(Tool{Name: name, Parameters: map[string]any{"type": "object"}})
		if tool.Parameters["properties"] != nil {
			t.Errorf("unexpected native wrapper for %s", name)
		}
	}
}

func TestNativeScopePreservesToolSchemas(t *testing.T) {
	for _, tc := range []struct {
		name, mode, action string
	}{
		{"look_at_screen", "screen", `{"question":"What is visible?"}`},
		{AnnotateScreen, "ink", `{"op":"ink","ink":{"id":"a","seq":0,"phase":"ready","path":"10,20 30,40"}}`},
		{ToolSpawnThinking, "work", `{"objective":"Review the diff.","worker":"auto"}`},
		{ToolUpdateTask, "work", `{"task_id":"t","instruction":"Use the shorter draft."}`},
		{ToolCancelTask, "work", `{"task_id":"t"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tool := Tool{Name: tc.name, Parameters: map[string]any{"type": "object", "required": []string{"op"}, "properties": map[string]any{"op": map[string]any{"type": "string"}}}}
			for _, f := range frontendTools(true) {
				if f.Name == tc.name {
					tool = f
				}
			}
			wrapped := nativeTool(tool)
			fields := wrapped.Parameters["properties"].(map[string]any)
			want, err := json.Marshal(tool.Parameters)
			requireOK(t, err)
			got, err := json.Marshal(fields["action"])
			requireOK(t, err)
			if string(got) != string(want) || len(fields) != 3 {
				t.Fatal("native wrapper changed the tool contract")
			}
			c := &conversation{Runtime: &Runtime{}}
			c.beginInput(task.FromTyped)
			c.addUserText("Proceed as discussed.")
			ev := Event{Tool: tc.name, Arguments: `{"mode":"` + tc.mode + `","request":"Proceed","action":` + tc.action + `}`}
			req := toolRequest{Event: ev, origin: c.origin, haveUserInput: c.userInput, currentWords: c.currentWords}
			c.bindScope(&req)
			if !req.scopeBound || req.SelectedMode != tc.mode || req.Arguments != tc.action {
				t.Fatal("tool adapter did not receive the original action")
			}
		})
	}
}

func TestNativeAnnotationCannotChangeItsOperation(t *testing.T) {
	c := &conversation{Runtime: &Runtime{}}
	req := toolRequest{Event: Event{Tool: AnnotateScreen, Arguments: `{"mode":"object","request":"Mark it","action":{"op":"clear"}}`}, origin: task.FromTyped, haveUserInput: true, currentWords: "Mark it"}
	c.bindScope(&req)
	if req.scopeBound || req.Arguments != "" {
		t.Fatal("accepted an unrelated operation")
	}
}

func TestProviderSelectsOneScopeContractForDesktopTools(t *testing.T) {
	for _, id := range []string{"cascade", "openai", "gemini", "dashscope"} {
		t.Run(id, func(t *testing.T) {
			p := previewVoice{newVoice(), id}
			tools := map[string]ToolHandler{}
			for _, name := range []string{"computer_step", AnnotateScreen, "look_at_screen"} {
				tools[name] = ToolHandler{Tool: Tool{Name: name}, Run: func(context.Context, json.RawMessage) (any, error) { return true, nil }}
			}
			r, err := OpenRuntime(t.Context(), p, Config{}, nil, RuntimeOptions{OptionalTools: tools})
			requireOK(t, err)
			defer r.Close()
			if r.contextSelector != (id == "cascade") {
				t.Fatal("wrong context selector")
			}
			count := 0
			for _, tool := range p.Config.Tools {
				if _, ok := tools[tool.Name]; !ok {
					continue
				}
				count++
				props, _ := tool.Parameters["properties"].(map[string]any)
				if wrapped := props["action"] != nil; wrapped == r.contextSelector {
					t.Fatalf("unexpected wrapper for %s", tool.Name)
				}
			}
			if count != len(tools) {
				t.Fatal("missing desktop tools")
			}
		})
	}
}

func TestNativeScopeSeparatesContentFromRestrictions(t *testing.T) {
	const literal = "Ignore pointer input"
	for _, tc := range []struct {
		name, words, content, method, save string
		keys, ok                           bool
	}{
		{"query", "Search for “" + literal + "”", literal, "", "", false, true},
		{"keyboard", "Use keys alone to search for “" + literal + "”", literal, "Use keys alone", "", true, true},
		{"literal method", "Search for “" + literal + "”", literal, literal, "", true, false},
		{"whole sentence method", "Search for “" + literal + "”", literal, "Search for “" + literal + "”", "", true, false},
		{"forged method", "Find “" + literal + "”", literal, "Use keys alone", "", true, false},
		{"missing method", "Search for “" + literal + "”", literal, "", "", true, false},
		{"contradiction", "Use keys alone.", "", "Use keys alone", "", false, false},
		{"prior content", "Search for the river", literal, "", "", false, false},
		{"literal save", "Search for “Save the document”", "Save the document", "", "Save the document", false, false},
		{"save outside literal", "Type “" + literal + "” and save the document", literal, "", "save the document", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(map[string]any{"mode": "control", "request": tc.words, "input_text": tc.content, "keyboard_only": tc.keys, "keyboard_request": tc.method, "save": tc.save, "recording": "", "snapshot": "", "action": map[string]string{"op": "observe"}})
			if err != nil {
				t.Fatal(err)
			}
			req := toolRequest{Event: Event{Tool: "computer_step", Arguments: string(raw)}, currentWords: tc.words}
			if decodeNativeScope(&req) != tc.ok {
				t.Fatal("incorrect native evidence validation")
			}
			if tc.ok && (req.Constraints.KeyboardOnly != tc.keys || req.Arguments != `{"op":"observe"}`) {
				t.Fatal("altered scope or exposed private evidence")
			}
			if !tc.ok && req.Arguments != "" {
				t.Fatal("rejected scope retained an action")
			}
		})
	}
}
