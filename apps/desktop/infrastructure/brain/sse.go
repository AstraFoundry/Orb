package brain

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"orb.local/core/application"
)

// errStreamDone stops the reader after a terminal [DONE] event.
var errStreamDone = errors.New("stream done")

type toolAcc struct {
	id   string
	name string
	args strings.Builder
}

type toolMap map[int]*toolAcc

func (m toolMap) add(index int, id, name, arguments string) {
	t := m[index]
	if t == nil {
		t = &toolAcc{}
		m[index] = t
	}
	if id != "" {
		t.id = id
	}
	if name != "" {
		t.name = name
	}
	if arguments != "" {
		t.args.WriteString(arguments)
	}
}

func (m toolMap) list() []application.ToolCall {
	if len(m) == 0 {
		return nil
	}
	idxs := make([]int, 0, len(m))
	for i := range m {
		idxs = append(idxs, i)
	}
	sort.Ints(idxs)
	out := make([]application.ToolCall, 0, len(idxs))
	for _, i := range idxs {
		t := m[i]
		if t.name == "" && t.id == "" {
			continue
		}
		out = append(out, application.ToolCall{
			ID:        t.id,
			Name:      t.name,
			Arguments: t.args.String(),
		})
	}
	return out
}

type streamState struct {
	sentDone  bool
	toolsSent bool
	tools     toolMap
}

func (st *streamState) emit(d application.BrainDelta, send func(application.BrainDelta) bool) bool {
	if d.Done {
		if st.sentDone {
			return true
		}
		st.sentDone = true
	}
	return send(d)
}

type sseChunk struct {
	Choices []struct {
		Delta struct {
			Content   *string `json:"content"`
			ToolCalls []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
}

// decodeSSE reads an OpenAI-style event stream. Tool-call fragments are
// accumulated by index and emitted once, when the chunk carries a finish
// reason or the stream ends. reasoning_content is ignored so it is not spoken.
func decodeSSE(r io.Reader, st *streamState, send func(application.BrainDelta) bool) error {
	if st.tools == nil {
		st.tools = toolMap{}
	}
	br := bufio.NewReaderSize(r, 64*1024)
	var data strings.Builder
	flushData := func() error {
		if data.Len() == 0 {
			return nil
		}
		payload := strings.TrimSpace(data.String())
		data.Reset()
		if payload == "" {
			return nil
		}
		if payload == "[DONE]" {
			if err := st.finish(send); err != nil {
				return err
			}
			return errStreamDone
		}
		return st.apply(payload, send)
	}
	for {
		line, err := br.ReadString('\n')
		if len(line) > 0 {
			line = strings.TrimRight(line, "\r\n")
			switch {
			case line == "":
				if err2 := flushData(); err2 != nil {
					if errors.Is(err2, errStreamDone) {
						return nil
					}
					return err2
				}
			case strings.HasPrefix(line, ":"):
				// SSE comment / keep-alive.
			case strings.HasPrefix(line, "data:"):
				v := strings.TrimPrefix(line, "data:")
				v = strings.TrimPrefix(v, " ")
				if data.Len() > 0 {
					data.WriteByte('\n')
				}
				data.WriteString(v)
			}
		}
		if err != nil {
			if err == io.EOF {
				if err2 := flushData(); err2 != nil {
					if errors.Is(err2, errStreamDone) {
						return nil
					}
					return err2
				}
				return st.finish(send)
			}
			return err
		}
	}
}

func (st *streamState) apply(payload string, send func(application.BrainDelta) bool) error {
	var chunk sseChunk
	if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
		return fmt.Errorf("brain: stream chunk: %w", err)
	}
	if len(chunk.Choices) == 0 {
		return nil
	}
	choice := chunk.Choices[0]
	if choice.Delta.Content != nil && *choice.Delta.Content != "" {
		if !st.emit(application.BrainDelta{Text: *choice.Delta.Content}, send) {
			return io.EOF
		}
	}
	for _, tc := range choice.Delta.ToolCalls {
		st.tools.add(tc.Index, tc.ID, tc.Function.Name, tc.Function.Arguments)
	}
	if choice.FinishReason != nil && *choice.FinishReason != "" {
		if !st.flushTools(send) {
			return io.EOF
		}
	}
	return nil
}

func (st *streamState) flushTools(send func(application.BrainDelta) bool) bool {
	if st.toolsSent {
		return true
	}
	calls := st.tools.list()
	st.toolsSent = true
	if len(calls) == 0 {
		return true
	}
	return st.emit(application.BrainDelta{ToolCalls: calls}, send)
}

func (st *streamState) finish(send func(application.BrainDelta) bool) error {
	if !st.flushTools(send) {
		return io.EOF
	}
	st.emit(application.BrainDelta{Done: true}, send)
	return nil
}
