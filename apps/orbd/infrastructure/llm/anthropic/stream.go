package anthropic

import (
	"encoding/json"
	"errors"
	"io"
	"strings"

	"orb.local/core/llm"
	"orb.local/orbd/infrastructure/llm/internal/wire"
)

type streamEvent struct {
	Type  string `json:"type"`
	Index int    `json:"index"`
	Block block  `json:"content_block"`
	Delta struct {
		Type      string `json:"type"`
		Text      string `json:"text"`
		Partial   string `json:"partial_json"`
		Thinking  string `json:"thinking"`
		Signature string `json:"signature"`
		Stop      string `json:"stop_reason"`
	} `json:"delta"`
}

type assembly struct {
	block
	text    strings.Builder
	partial strings.Builder
	closed  bool
}

func decode(reader io.Reader, emit func(llm.Delta) bool) error {
	var blocks []*assembly
	var reason string
	return wire.SSE(reader, func(data []byte) (bool, error) {
		var event streamEvent
		if json.Unmarshal(data, &event) != nil {
			return false, errors.New("invalid Claude stream event")
		}
		switch event.Type {
		case "error":
			return false, errors.New("the Claude stream failed")
		case "content_block_start":
			if event.Index != len(blocks) {
				return false, errors.New("invalid Claude content block index")
			}
			part := &assembly{block: event.Block}
			blocks = append(blocks, part)
			if part.Type == "text" && part.Text != "" {
				part.text.WriteString(part.Text)
				return !emit(llm.Delta{Text: part.Text}), nil
			}
		case "content_block_delta", "content_block_stop":
			if event.Index < 0 || event.Index >= len(blocks) || blocks[event.Index].closed {
				return false, errors.New("invalid Claude content block update")
			}
			part := blocks[event.Index]
			if event.Type == "content_block_stop" {
				part.closed = true
				return false, nil
			}
			return !part.apply(event, emit), nil
		case "message_delta":
			if event.Delta.Stop != "" {
				reason = event.Delta.Stop
			}
		case "message_stop":
			return true, finish(blocks, reason, emit)
		}
		return false, nil
	})
}

func (part *assembly) apply(event streamEvent, emit func(llm.Delta) bool) bool {
	switch event.Delta.Type {
	case "text_delta":
		part.text.WriteString(event.Delta.Text)
		return event.Delta.Text == "" || emit(llm.Delta{Text: event.Delta.Text})
	case "input_json_delta":
		part.partial.WriteString(event.Delta.Partial)
	case "thinking_delta":
		part.text.WriteString(event.Delta.Thinking)
	case "signature_delta":
		part.Signature += event.Delta.Signature
	}
	return true
}

func finish(blocks []*assembly, reason string, emit func(llm.Delta) bool) error {
	if reason != "end_turn" && reason != "tool_use" && reason != "stop_sequence" {
		return errors.New("Claude ended without a usable result")
	}
	var state []block
	out := llm.Delta{Done: true}
	for _, part := range blocks {
		if !part.closed {
			return errors.New("incomplete Claude content block")
		}
		switch part.Type {
		case "text":
			part.Text = part.text.String()
			if part.Text == "" {
				continue
			}
		case "thinking":
			if part.Signature == "" {
				return errors.New("incomplete Claude thinking block")
			}
			thought := ""
			if part.Thinking != nil {
				thought = *part.Thinking
			}
			thought += part.text.String()
			part.Thinking = &thought
		case "tool_use":
			if part.ID == "" || part.Name == "" {
				return errors.New("incomplete Claude tool call")
			}
			input := string(part.Input)
			if part.partial.Len() != 0 {
				input = part.partial.String()
			}
			args, err := wire.Object(input)
			if err != nil {
				return err
			}
			part.Input = args
			out.ToolCalls = append(out.ToolCalls, llm.ToolCall{ID: part.ID, Name: part.Name, Arguments: string(args)})
		}
		state = append(state, part.block)
	}
	if reason == "tool_use" && len(out.ToolCalls) == 0 {
		return errors.New("Claude finished without its tool calls")
	}
	if len(state) != 0 {
		out.ProviderState, _ = json.Marshal(state)
	}
	emit(out)
	return nil
}
