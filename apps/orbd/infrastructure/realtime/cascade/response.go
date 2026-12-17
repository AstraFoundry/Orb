package cascade

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/core/memory"
	"orb.local/core/realtime"
)

const maxToolRounds = 8
const desktopRounds = 24
const inspectionSearches = 2

func (s *session) runResponse(ctx context.Context, r *response, messages []llm.Message, announcement bool) {
	defer r.cancel()
	event := func(kind realtime.EventKind, text string) {
		s.emit(ctx, realtime.Event{Kind: kind, ResponseID: r.id, Text: text})
	}
	event(realtime.ResponseStarted, "")
	var clauses chan string
	var spoken chan error
	queue := func(string) error { return nil }
	writeClause := queue
	if !s.cfg.TextOnly {
		clauses = make(chan string, 4)
		spoken = make(chan error, 1)
		go func() { spoken <- s.synthesize(ctx, r.id, clauses) }()
		// Apply the same stage limits as the daemon. Keep streaming the
		// full text to history even when the spoken summary is complete.
		queue = func(text string) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case clauses <- text:
				return nil
			}
		}
		var spokenText string
		var full bool
		writeClause = func(text string) error {
			if full {
				return nil
			}
			if _, note := realtime.StageCaption(spokenText + text); note != "" && spokenText != "" {
				full = true
				return nil
			}
			spokenText += text
			return queue(text)
		}
	}
	// Status is temporary. The stage and speech budget start afresh
	// when a decision arrives. Both use this response's audio order.
	progress := func(text string) error {
		event(realtime.ResponseProgress, text)
		return queue(text)
	}
	complete, err := s.complete(ctx, r, messages, announcement, event, writeClause, progress)
	var speechErr error
	if clauses != nil {
		close(clauses)
		speechErr = <-spoken
	}
	switch {
	case ctx.Err() != nil:
		s.emit(ctx, realtime.Event{Kind: realtime.ResponseDone, ResponseID: r.id, Interrupted: true})
	case err != nil || speechErr != nil:
		event(realtime.Error, "The voice reply could not finish.")
		s.emit(ctx, realtime.Event{Kind: realtime.ResponseDone, ResponseID: r.id, Interrupted: true})
	default:
		event(realtime.ResponseDone, "")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active == r {
		s.active = nil
		if !announcement && ctx.Err() == nil && err == nil && speechErr == nil {
			// Keep a bounded, complete history without leaving orphan tool outputs.
			history := dialogueHistory(complete)
			// A completed visual cue lives on the desktop. Retaining only the
			// user's command teaches the next turn to replay it.
			if len(history) != 1 || history[0].Role != "user" || !finalPoint(complete[len(complete)-1].Content) {
				s.history = append(s.history, history...)
			}
			for len(s.history) > 40 {
				end := 1
				for end < len(s.history) && s.history[end].Role != "user" {
					end++
				}
				s.history = s.history[end:]
			}
		}
	}
}

func (s *session) complete(ctx context.Context, r *response, messages []llm.Message, announcement bool, event func(realtime.EventKind, string), speak, progress func(string) error) ([]llm.Message, error) {
	if r.clarification != "" {
		event(realtime.ResponseText, r.clarification)
		if err := speak(r.clarification); err != nil {
			return nil, err
		}
		return []llm.Message{messages[len(messages)-1], {Role: "assistant", Content: r.clarification}}, nil
	}
	var tools []llm.Tool
	if !announcement {
		for _, tool := range s.cfg.Tools {
			if tool.Name == "computer_step" {
				tool = desktopTool(tool, messages[len(messages)-1].Content)
			}
			tools = append(tools, llm.Tool(tool))
		}
	}
	first := len(messages) - 1 // Record only messages added by this turn.
	desktopEnabled := slices.ContainsFunc(tools, func(t llm.Tool) bool { return t.Name == "computer_step" })
	if desktopEnabled && explicitStop(messages[first].Content) {
		// End sharing through the normal host path. The final user words
		// suffice here. Do not fetch another view or wait for inference.
		_, result := s.initialDesktop(ctx, r, `{"op":"stop"}`)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var receipt struct{ Status string }
		line := application.Phrase(application.Language(s.cfg.Language), "I couldn't confirm the stop.", "我无法确认是否已停止。")
		if json.Unmarshal([]byte(result), &receipt) == nil && receipt.Status == "stopped" {
			line = s.desktopStopCue(result, nil)
		}
		event(realtime.ResponseText, line)
		return append(messages[first:], llm.Message{Role: "assistant", Content: line}), speak(line)
	}
	followChanges := false
	if !announcement && s.cfg.PrimeDesktop {
		messages, followChanges = s.primeDesktop(ctx, r, messages)
		if followChanges && desktopEnabled && ctx.Err() == nil {
			if line := s.switchCue(messages[first:], true); line != "" {
				event(realtime.ResponseText, line)
				return append(messages[first:], llm.Message{Role: "assistant", Content: line}), speak(line)
			}
		}
		// A failed initial observation never enables automatic follow-ups.
		followChanges = followChanges && desktopEnabled && realtime.MultipleDesktopSteps(messages[first].Content)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	// A desktop edit can span multiple dialogs. Count its bounded, single
	// observation/action requests separately from general delegation.
	desktop, other := 0, 0
	inspect := desktopEnabled && !announcement && realtime.InspectionOnly(messages[first].Content)
	// First-round text from a desktop-enabled session has no current
	// action receipt, even when the user has not enabled live sharing.
	var views windowHistory
	observationOnly := desktopEnabled
	var plan *editPlan
	var retryPlan []llm.Message
	retried := make(map[[sha256.Size]byte]bool)
	for round := 0; round <= maxToolRounds+desktopRounds; round++ {
		if inspect && desktop == inspectionSearches {
			tools = slices.DeleteFunc(slices.Clone(tools), func(t llm.Tool) bool { return t.Name == "computer_step" || t.Name == "look_at_screen" })
		}
		req := llm.Request{Messages: messages, Tools: tools, MaxTokens: 512}
		planBudget := min(desktopRounds-desktop, desktopRounds+maxToolRounds-round)
		var editor *editorView
		if desktopEnabled && !inspect && plan == nil {
			editor = offerPlan(&req, messages[first:], planBudget)
		}
		if s.cfg.PrimeDesktop && !announcement && s.cfg.WindowPreview != nil {
			// Only the automatic observation can be folded into the question.
			// Never elide a model-requested tool result or a delivered input.
			req.DescribeWindow = round == 0 && len(messages) == first+3 && inspect
			req.WindowPreview = nextPreview(s.cfg.WindowPreview, r.id, messages[first:])
		}
		if retryPlan != nil {
			editor.repairRequest(&req, retryPlan)
		}
		// A partial Undo warrants another proposal only for an explicit
		// restoration. Keep the ordinary round cap, event path, desktop
		// frame, user review, interruption and host revalidation for each.
		var reply llm.Message
		var sketch *inkStream
		if round == 0 && desktopEnabled && !inspect && req.WindowPreview != nil && realtime.OverlayOnly(messages[first].Content) && !realtime.ReplacePriorInk(messages[first].Content) {
			sketch = &inkStream{send: func(args string) string {
				_, receipt := s.initialDesktop(ctx, r, args)
				return receipt
			}}
		}
		var err error
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if plan != nil {
			reply = llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{plan.pending[0].call}}
		} else if desktopEnabled && !announcement && !inspect && continueUndo(messages[first:]) {
			reply = llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{
				ID: "call_" + rand.Text(), Name: "computer_step",
				Arguments: `{"op":"key","key":"undo","continue_undo":true}`,
			}}}
		} else if reply, err = s.streamResponse(ctx, req, event, speak, observationOnly, &views, sketch); err != nil {
			return nil, err
		}
		// Some completions end with no content or tool call. Retry only
		// before any output or side effect. Interruption and errors propagate.
		if (round == 0 || observationOnly) && retryPlan == nil && !announcement && reply.Content == "" && len(reply.ToolCalls) == 0 && ctx.Err() == nil {
			retry := messages
			if observationOnly {
				retry = slices.Clone(messages)
				retry[0].Content += "\nNo action has been taken this turn. If a desktop action is required call computer_step. A spoken cue alone cannot perform it."
			}
			reply, err = s.stream(ctx, llm.Request{Messages: retry, Tools: req.Tools, MaxTokens: max(1024, req.MaxTokens)}, event, speak, observationOnly, &views)
			if err != nil {
				return nil, err
			}
			if reply.Content == "" && len(reply.ToolCalls) == 0 {
				return nil, errors.New("empty initial voice completion")
			}
		}
		if len(reply.ToolCalls) == 0 {
			if desktop > 0 && strings.TrimSpace(reply.Content) == "" {
				// An empty completion after input is not a positive result.
				reply.Content = s.progressCue(messages[first:])
				event(realtime.ResponseText, reply.Content)
				if err := speak(reply.Content); err != nil {
					return nil, err
				}
			}
			return append(messages, reply)[first:], nil
		}
		if announcement || len(reply.ToolCalls) > 32 {
			break
		}
		// Expand only a single planner proposal. A stop always wins over
		// any other calls. No part of an invalid plan reaches the host.
		if retryPlan != nil || slices.ContainsFunc(reply.ToolCalls, planProposal) {
			if stop, ok := desktopStop(reply.ToolCalls); ok {
				reply.ToolCalls = []llm.ToolCall{stop}
			} else {
				issue := "Propose one plan without other calls."
				if len(reply.ToolCalls) == 1 {
					plan, issue = editor.prepare(reply.ToolCalls[0], planBudget)
				}
				if plan == nil {
					if editor != nil && !retried[editor.digest()] {
						retried[editor.digest()] = true
						retryPlan = retryEdits(messages, reply.ToolCalls, issue)
						continue
					}
					line := s.progressCue(messages[first:])
					event(realtime.ResponseText, line)
					return append(messages[first:], llm.Message{Role: "assistant", Content: line}), speak(line)
				}
				if plan.rewrite {
					plan, _ = s.reviewRewrite(ctx, messages[first].Content, editor, plan)
					if ctx.Err() != nil {
						return nil, ctx.Err()
					}
					if plan == nil {
						line := application.Phrase(application.Language(s.cfg.Language), "I paused before applying the draft.", "已暂停，草稿未写入。")
						event(realtime.ResponseText, line)
						return append(messages[first:], llm.Message{Role: "assistant", Content: line}), speak(line)
					}
				}
				reply.ToolCalls = []llm.ToolCall{plan.pending[0].call}
			}
		}
		retryPlan = nil
		// Each desktop ID is valid for a single view. Two calls from the
		// same completion cannot safely act on each other's new view.
		if slices.ContainsFunc(reply.ToolCalls, func(c llm.ToolCall) bool { return c.Name == "computer_step" }) {
			desktop++
			if desktopEnabled {
				// No speculative narration while an input awaits review.
				// A first read can have one short provisional caption.
				if round == 0 && !s.cfg.TextOnly && strings.TrimSpace(reply.Content) != "" && singleRead(reply.ToolCalls) {
					if err := progress(application.Phrase(application.Language(s.cfg.Language), "I'll check.", "我看看。")); err != nil {
						return nil, err
					}
				}
				reply.Content = ""
			}
			if stop, ok := desktopStop(reply.ToolCalls); ok {
				reply.ToolCalls = []llm.ToolCall{stop}
			} else if r.holdSave && slices.ContainsFunc(reply.ToolCalls, saveCommand) {
				line := application.Phrase(application.Language(s.cfg.Language), "I paused Save. What should I do next?", "已暂停保存。接下来怎么做？")
				event(realtime.ResponseText, line)
				return append(messages, llm.Message{Role: "assistant", Content: line})[first:], speak(line)
			} else if inspect && desktop > inspectionSearches {
				line := application.Phrase(application.Language(s.cfg.Language), "I can’t verify that from this view.", "当前画面无法确认。")
				event(realtime.ResponseText, line)
				return append(messages, llm.Message{Role: "assistant", Content: line})[first:], speak(line)
			} else if desktop > desktopRounds {
				line := application.Phrase(application.Language(s.cfg.Language), "I reached the step limit. Please check the result.", "已到操作上限，请检查结果。")
				event(realtime.ResponseText, line)
				if err := speak(line); err != nil {
					return nil, err
				}
				return append(messages, llm.Message{Role: "assistant", Content: line})[first:], nil
			} else if len(reply.ToolCalls) > 1 {
				messages = append(messages, reply)
				for _, call := range reply.ToolCalls {
					messages = append(messages, llm.Message{Role: "tool", ToolCallID: call.ID, Content: `{"error":"Batch skipped. None of these calls ran. Request one desktop step, wait for its new view, then decide."}`})
				}
				continue
			}
		} else {
			other++
			if other > maxToolRounds {
				break
			}
		}
		messages = append(messages, reply)
		outputs := make(map[string]chan string, len(reply.ToolCalls))
		for _, call := range reply.ToolCalls {
			if call.ID == "" || outputs[call.ID] != nil {
				return nil, errors.New("invalid cascade tool call ID")
			}
			outputs[call.ID] = make(chan string, 1)
		}
		s.mu.Lock()
		r.outputs = cloneOutputs(outputs)
		if slices.ContainsFunc(reply.ToolCalls, func(call llm.ToolCall) bool { return call.Name == "computer_step" }) {
			r.intent.pendingSave = slices.ContainsFunc(reply.ToolCalls, saveCommand)
			r.intent.request = keepTail(messages[first].Content, 2000)
		}
		s.mu.Unlock()
		for _, call := range reply.ToolCalls {
			s.emit(ctx, realtime.Event{Kind: realtime.ToolCall, ResponseID: r.id, CallID: call.ID, Tool: call.Name, Arguments: call.Arguments})
		}
		for _, call := range reply.ToolCalls {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case output := <-outputs[call.ID]:
				if call.Name == "computer_step" {
					if saveCommand(call) {
						s.mu.Lock()
						r.intent.pendingSave = false
						s.mu.Unlock()
					}
					messages = expireEarlierViews(messages, first)
					var view struct{ Status, Error string }
					valid := json.Unmarshal([]byte(output), &view) == nil && view.Error == ""
					if !valid || view.Status != "observed" {
						observationOnly = false
					}
					if name := captureReceipt(call, view.Status); valid && name != "" {
						s.mu.Lock()
						if s.active == r && ctx.Err() == nil {
							r.intent.capture = name
						}
						s.mu.Unlock()
					}
				} else {
					observationOnly = false
				}
				messages = append(messages, llm.Message{Role: "tool", ToolCallID: call.ID, Content: output})
				// A single terminal host receipt needs no reinterpretation.
				if len(reply.ToolCalls) == 1 && call.Name == "computer_step" {
					line := s.desktopStopCue(output, messages[first:])
					if plan != nil && line == "" {
						if !plan.advance(messages[first:]) {
							line = application.Phrase(application.Language(s.cfg.Language), "I paused the edits. Please check the document.", "我已暂停修改，请核对文档。")
						}
						if len(plan.pending) == 0 {
							plan = nil
						}
					}
					if line != "" {
						event(realtime.ResponseText, line)
						if err := speak(line); err != nil {
							return nil, err
						}
						messages = append(messages, llm.Message{Role: "assistant", Content: line})
						return messages[first:], nil
					}
				}
				// A capture or explicit switch consumes its frame. Obtain
				// the next observation through the normal live-sharing gate
				// before asking the planner for the next action.
				if followChanges && len(reply.ToolCalls) == 1 && refreshAfter(call, output) {
					if ctx.Err() != nil {
						return nil, ctx.Err()
					}
					messages, followChanges = s.primeDesktop(ctx, r, messages)
					if ctx.Err() != nil {
						return nil, ctx.Err()
					}
				}
				// End a single final pointing call only on a positive
				// host receipt. Never shortcut an edit, refusal or mixed batch.
				if len(reply.ToolCalls) == 1 && call.Name == "computer_step" && finalPoint(output) {
					cue := s.pointCue()
					event(realtime.ResponseText, cue)
					if err := speak(cue); err != nil {
						return nil, err
					}
					return messages[first:], nil
				}
				// Qwen Live separates foreground acknowledgment from the
				// asynchronous result. Once Orb accepted a single task, a
				// second completion has no worker evidence to summarize.
				if len(reply.ToolCalls) == 1 && call.Name == realtime.ToolPostNote {
					var receipt struct {
						Posted bool
						Say    string
					}
					if json.Unmarshal([]byte(output), &receipt) == nil && receipt.Posted && receipt.Say != "" {
						if strings.TrimSpace(reply.Content) == "" {
							event(realtime.ResponseText, receipt.Say)
							if err := speak(receipt.Say); err != nil {
								return nil, err
							}
							messages = append(messages, llm.Message{Role: "assistant", Content: receipt.Say})
						}
						return messages[first:], nil
					}
				}
				if len(reply.ToolCalls) == 1 && call.Name == realtime.ToolSpawnThinking {
					var receipt struct {
						Accepted bool   `json:"accepted"`
						ID       string `json:"task_id"`
					}
					if json.Unmarshal([]byte(output), &receipt) == nil && receipt.Accepted && receipt.ID != "" {
						if strings.TrimSpace(reply.Content) == "" {
							ack := application.Phrase(application.Language(s.cfg.Language), "I'll let you know when I have a result.", "有结果我会告诉你。")
							event(realtime.ResponseText, ack)
							if err := speak(ack); err != nil {
								return nil, err
							}
							messages = append(messages, llm.Message{Role: "assistant", Content: ack})
						}
						return messages[first:], nil
					}
				}
			}
		}
	}
	return nil, errors.New("cascade exceeded the tool call limit")
}

func cloneOutputs(src map[string]chan string) map[string]chan string {
	dst := make(map[string]chan string, len(src))
	for id, output := range src {
		dst[id] = output
	}
	return dst
}

func (s *session) stream(ctx context.Context, req llm.Request, event func(realtime.EventKind, string), speak func(string) error, observationOnly bool, views *windowHistory) (llm.Message, error) {
	return s.streamResponse(ctx, req, event, speak, observationOnly, views, nil)
}

func (s *session) streamResponse(ctx context.Context, req llm.Request, event func(realtime.EventKind, string), speak func(string) error, observationOnly bool, views *windowHistory, sketch *inkStream) (llm.Message, error) {
	req.StreamArguments = sketch != nil
	req.NavigationProgress = views.track(&req)
	reply := llm.Message{Role: "assistant"}
	deltas, err := s.provider.model.Stream(ctx, req)
	if err != nil {
		return reply, err
	}
	var line string
	var text strings.Builder
	// A typed memory turn can claim success before its tool even runs.
	// Hold short preambles until the call is known. Keep speech streaming
	// immediately and release longer answers as soon as they exceed the cap.
	hold := s.cfg.TextOnly && slices.ContainsFunc(req.Tools, func(t llm.Tool) bool { return t.Name == memory.ToolName })
	// A receipt for one visible field cannot verify another edit. A
	// desktop completion may also contain a late tool call. Resolve the
	// bounded model response before sending either words or audio.
	guardDesktop := observationOnly || slices.ContainsFunc(req.Tools, func(t llm.Tool) bool { return t.Name == "computer_step" })
	for {
		select {
		case <-ctx.Done():
			return reply, ctx.Err()
		case delta, ok := <-deltas:
			if delta.Err != nil {
				return reply, delta.Err
			}
			if delta.Text != "" {
				text.WriteString(delta.Text)
				if !guardDesktop {
					if !hold {
						event(realtime.ResponseText, delta.Text)
					} else if utf8.RuneCountInString(text.String()) > 96 {
						event(realtime.ResponseText, text.String())
						hold = false
					}
					line += delta.Text
					for end := clauseEnd(line); end > 0; end = clauseEnd(line) {
						if err := speak(line[:end]); err != nil {
							return reply, err
						}
						line = line[end:]
					}
				}
			}
			if sketch != nil && delta.ArgumentFragment != nil {
				sketch.accept(*delta.ArgumentFragment)
			}
			reply.ToolCalls = append(reply.ToolCalls, delta.ToolCalls...)
			if !ok || delta.Done {
				if sketch != nil && !sketch.finish(reply.ToolCalls) {
					return reply, errors.New("inconsistent ink stream")
				}
				reply.Content = text.String()
				if guardDesktop && reply.Content != "" {
					if hold && slices.ContainsFunc(reply.ToolCalls, func(call llm.ToolCall) bool { return call.Name == memory.ToolName }) {
						reply.Content = ""
						return reply, nil
					}
					if slices.ContainsFunc(reply.ToolCalls, func(call llm.ToolCall) bool { return call.Name == "computer_step" }) {
						// The turn coordinator decides whether to give
						// a transient observation cue. Never read a plan
						// aloud as the outcome of the pending action.
						return reply, nil
					}
					// A follow-up tool can also carry a plan or a
					// preliminary answer. Save the speech budget for
					// its receipt or the final response.
					if len(reply.ToolCalls) > 0 && usedDesktop(req.Messages) {
						reply.Content = ""
						return reply, nil
					}
					protected := protectedWrite.MatchString(reply.Content)
					claim := externalEffect.MatchString(reply.Content) || unsupportedConclusion(req.Messages, reply.Content, req.NavigationProgress)
					if observationOnly && strings.EqualFold(strings.TrimSpace(reply.Content), s.pointCue()) || len(reply.ToolCalls) > 0 && (protected || claim || reportsDesktopAction(reply.Content)) {
						reply.Content = ""
					} else {
						if protected {
							reply.Content = application.Phrase(application.Language(s.cfg.Language), "I cannot verify entry in protected fields.", "我无法核验受保护字段的输入。")
						} else if claim {
							reply.Content = s.progressCue(req.Messages)
						} else if observationOnly && reportsDesktopAction(reply.Content) {
							reply.Content = application.Phrase(application.Language(s.cfg.Language), "I haven't taken an action yet.", "我还没有操作。")
						} else if len(reply.ToolCalls) == 0 {
							reply.Content = s.boundSaveReport(req.Messages, reply.Content)
						}
						event(realtime.ResponseText, reply.Content)
						// Use the same caption as the home stage. A
						// batch synthesizer can return the first sentence
						// before generating the second.
						line, _ = realtime.StageCaption(reply.Content)
						for end := clauseEnd(line); end > 0; end = clauseEnd(line) {
							if err := speak(line[:end]); err != nil {
								return reply, err
							}
							line = line[end:]
						}
					}
				} else if hold && reply.Content != "" {
					if slices.ContainsFunc(reply.ToolCalls, func(call llm.ToolCall) bool { return call.Name == memory.ToolName }) {
						reply.Content = ""
					} else {
						event(realtime.ResponseText, reply.Content)
					}
				}
				if strings.TrimSpace(line) != "" {
					err = speak(line)
				}
				return reply, err
			}
		}
	}
}

// Each sentence can enter Kokoro while the model streams the following one.
func clauseEnd(text string) int {
	lastSpace := 0
	for index, r := range text {
		end := index + utf8.RuneLen(r)
		switch r {
		case '!', '?', '。', '！', '？', '\n':
			return end
		case '.':
			if end < len(text) && text[end] == ' ' {
				return end
			}
		case ' ':
			lastSpace = end
		}
		if end >= 240 {
			if lastSpace > 0 {
				return lastSpace
			}
			return end
		}
	}
	return 0
}

func (s *session) synthesize(ctx context.Context, id string, clauses <-chan string) error {
	var speechErr error
	for clause := range clauses {
		clause = strings.TrimSpace(clause)
		if clause == "" || speechErr != nil || ctx.Err() != nil {
			continue
		}
		isCue := clause == s.pointCue()
		if isCue {
			s.mu.Lock()
			chunks := s.pointAudio
			s.mu.Unlock()
			if len(chunks) > 0 {
				for _, pcm := range chunks {
					if ctx.Err() != nil {
						return ctx.Err()
					}
					s.emit(ctx, realtime.Event{Kind: realtime.ResponseAudio, ResponseID: id, Audio: slices.Clone(pcm)})
				}
				continue
			}
		}
		var cue [][]byte
		size := 0
		stream := application.WithSpeechStatus(ctx)
		ch, err := s.provider.voice.Speak(stream, clause, application.Language(s.cfg.Language), s.cfg.Voice)
		if err != nil {
			speechErr = err
			continue
		}
		heard := false
	Audio:
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case samples, ok := <-ch:
				if !ok {
					break Audio
				}
				if len(samples) > 0 {
					heard = true
					pcm := encodePCM(samples)
					if isCue {
						size += len(pcm)
						if size <= 96000 && len(cue) < 256 {
							cue = append(cue, slices.Clone(pcm))
						} else {
							isCue = false
						}
					}
					s.emit(ctx, realtime.Event{Kind: realtime.ResponseAudio, ResponseID: id, Audio: pcm})
				}
			}
		}
		if err := application.SpeechError(stream); err != nil {
			speechErr = err
			continue
		}
		if isCue && heard && ctx.Err() == nil {
			s.mu.Lock()
			s.pointAudio = cue
			s.mu.Unlock()
		}
		if !heard {
			speechErr = errors.New("speech synthesis returned no audio")
		}
	}
	return speechErr
}

func encodePCM(samples []float32) []byte {
	pcm := make([]byte, len(samples)*2)
	for i, sample := range samples {
		n := int16(max(-32768, min(32767, sample*32768)))
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(n))
	}
	return pcm
}
