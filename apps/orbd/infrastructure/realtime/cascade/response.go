package cascade

import (
	"context"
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

func (s *session) runResponse(ctx context.Context, r *response, messages []llm.Message, announcement bool) {
	defer r.cancel()
	event := func(kind realtime.EventKind, text string) {
		s.emit(ctx, realtime.Event{Kind: kind, ResponseID: r.id, Text: text})
	}
	event(realtime.ResponseStarted, "")
	var clauses chan string
	var spoken chan error
	writeClause := func(string) error { return nil }
	if !s.cfg.TextOnly {
		clauses = make(chan string, 4)
		spoken = make(chan error, 1)
		go func() { spoken <- s.synthesize(ctx, r.id, clauses) }()
		// Apply the same stage limits as the daemon. Keep streaming the
		// full text to history even when the spoken summary is complete.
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
			select {
			case <-ctx.Done():
				return ctx.Err()
			case clauses <- text:
				return nil
			}
		}
	}
	complete, err := s.complete(ctx, r, messages, announcement, event, writeClause)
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
			s.history = append(s.history, complete...)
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

func (s *session) complete(ctx context.Context, r *response, messages []llm.Message, announcement bool, event func(realtime.EventKind, string), speak func(string) error) ([]llm.Message, error) {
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
			tools = append(tools, llm.Tool(tool))
		}
	}
	first := len(messages) - 1 // Record only messages added by this turn.
	for round := 0; round <= maxToolRounds; round++ {
		reply, err := s.stream(ctx, llm.Request{Messages: messages, Tools: tools, MaxTokens: 512}, event, speak)
		if err != nil {
			return nil, err
		}
		// Some completions end with no content or tool call. Retry only
		// before any output or side effect. Interruption and errors propagate.
		if round == 0 && !announcement && reply.Content == "" && len(reply.ToolCalls) == 0 && ctx.Err() == nil {
			reply, err = s.stream(ctx, llm.Request{Messages: messages, Tools: tools, MaxTokens: 1024}, event, speak)
			if err != nil {
				return nil, err
			}
			if reply.Content == "" && len(reply.ToolCalls) == 0 {
				return nil, errors.New("empty initial voice completion")
			}
		}
		messages = append(messages, reply)
		if len(reply.ToolCalls) == 0 {
			return messages[first:], nil
		}
		if announcement || round == maxToolRounds || len(reply.ToolCalls) > 32 {
			break
		}
		outputs := make(map[string]chan string, len(reply.ToolCalls))
		for _, call := range reply.ToolCalls {
			if call.ID == "" || outputs[call.ID] != nil {
				return nil, errors.New("invalid cascade tool call ID")
			}
			outputs[call.ID] = make(chan string, 1)
		}
		s.mu.Lock()
		r.outputs = cloneOutputs(outputs)
		s.mu.Unlock()
		for _, call := range reply.ToolCalls {
			s.emit(ctx, realtime.Event{Kind: realtime.ToolCall, ResponseID: r.id, CallID: call.ID, Tool: call.Name, Arguments: call.Arguments})
		}
		for _, call := range reply.ToolCalls {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case output := <-outputs[call.ID]:
				messages = append(messages, llm.Message{Role: "tool", ToolCallID: call.ID, Content: output})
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

func (s *session) stream(ctx context.Context, req llm.Request, event func(realtime.EventKind, string), speak func(string) error) (llm.Message, error) {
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
			reply.ToolCalls = append(reply.ToolCalls, delta.ToolCalls...)
			if !ok || delta.Done {
				reply.Content = text.String()
				if hold && reply.Content != "" {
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
		ch, err := s.provider.voice.Speak(ctx, clause, application.Language(s.cfg.Language), s.cfg.Voice)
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
					s.emit(ctx, realtime.Event{Kind: realtime.ResponseAudio, ResponseID: id, Audio: encodePCM(samples)})
				}
			}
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
