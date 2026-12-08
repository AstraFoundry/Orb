package llm

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"sort"
	"strings"
)

// maybeRewrite adjusts chat and Messages streams so Republic's parser matches
// the completion rules the previous adapters enforced: a chat tool stream
// without finish_reason is incomplete even when it ends in [DONE], a chat
// stream that finished without [DONE] is complete, tool-call indexes are
// applied in index order, and a Messages block that never stops fails the turn.
func maybeRewrite(path string, body io.ReadCloser) io.ReadCloser {
	if !strings.HasSuffix(path, "/chat/completions") && !strings.HasSuffix(path, "/messages") {
		return body
	}
	reader := bufio.NewReader(body)
	peek, err := reader.Peek(1)
	if err != nil || len(peek) == 0 || peek[0] == '{' {
		return readerCloser{Reader: reader, Closer: body}
	}
	if strings.HasSuffix(path, "/messages") {
		return &messagesSSE{r: reader, c: body}
	}
	return &chatSSE{r: reader, c: body}
}

type readerCloser struct {
	io.Reader
	io.Closer
}

type chatSSE struct {
	r         *bufio.Reader
	c         io.Closer
	pending   bytes.Buffer
	sawFinish bool
	sawDone   bool
	eof       bool
}

func (s *chatSSE) Close() error { return s.c.Close() }

func (s *chatSSE) Read(p []byte) (int, error) {
	if s.pending.Len() == 0 {
		if err := s.fill(); err != nil {
			return 0, err
		}
	}
	return s.pending.Read(p)
}

func (s *chatSSE) fill() error {
	for {
		if s.eof && s.pending.Len() == 0 {
			return io.EOF
		}
		payload, raw, err := readEvent(s.r)
		if err == io.EOF && len(raw) == 0 {
			s.eof = true
			if s.sawFinish && !s.sawDone {
				s.pending.WriteString("data: [DONE]\n\n")
				return nil
			}
			return io.EOF
		}
		if err != nil && err != io.EOF {
			return err
		}
		s.write(payload, raw)
		if err == io.EOF {
			s.eof = true
			if s.sawFinish && !s.sawDone {
				s.pending.WriteString("data: [DONE]\n\n")
			}
		}
		if s.pending.Len() > 0 {
			return nil
		}
		if s.eof {
			return io.EOF
		}
	}
}

func (s *chatSSE) write(payload string, raw []byte) {
	if payload == "[DONE]" {
		if !s.sawFinish {
			return
		}
		s.sawDone = true
		s.pending.Write(raw)
		return
	}
	finish, rewritten, ok := rewriteChat(payload)
	if finish != "" {
		s.sawFinish = true
	}
	if ok {
		s.pending.WriteString("data: ")
		s.pending.WriteString(rewritten)
		s.pending.WriteString("\n\n")
		return
	}
	s.pending.Write(raw)
}

func rewriteChat(payload string) (finish, rewritten string, ok bool) {
	var root map[string]any
	if json.Unmarshal([]byte(payload), &root) != nil {
		return "", "", false
	}
	choices, _ := root["choices"].([]any)
	reorder := false
	for _, choice := range choices {
		fields, _ := choice.(map[string]any)
		if reason, _ := fields["finish_reason"].(string); reason != "" {
			finish = reason
		}
		delta, _ := fields["delta"].(map[string]any)
		if delta == nil {
			delta, _ = fields["message"].(map[string]any)
		}
		if delta == nil {
			continue
		}
		calls, _ := delta["tool_calls"].([]any)
		if len(calls) < 2 {
			continue
		}
		sort.SliceStable(calls, func(i, j int) bool { return toolIndex(calls[i]) < toolIndex(calls[j]) })
		delta["tool_calls"] = calls
		reorder = true
	}
	if !reorder {
		return finish, "", false
	}
	raw, err := json.Marshal(root)
	if err != nil {
		return finish, "", false
	}
	return finish, string(raw), true
}

func toolIndex(v any) int {
	fields, _ := v.(map[string]any)
	switch n := fields["index"].(type) {
	case float64:
		return int(n)
	case int:
		return n
	default:
		return 0
	}
}

type messagesSSE struct {
	r       *bufio.Reader
	c       io.Closer
	pending bytes.Buffer
	open    map[int]bool
	eof     bool
}

func (s *messagesSSE) Close() error { return s.c.Close() }

func (s *messagesSSE) Read(p []byte) (int, error) {
	if s.pending.Len() == 0 {
		if err := s.fill(); err != nil {
			return 0, err
		}
	}
	return s.pending.Read(p)
}

func (s *messagesSSE) fill() error {
	for {
		if s.eof && s.pending.Len() == 0 {
			return io.EOF
		}
		payload, raw, err := readEvent(s.r)
		if err == io.EOF && len(raw) == 0 {
			s.eof = true
			return io.EOF
		}
		if err != nil && err != io.EOF {
			return err
		}
		s.write(payload, raw)
		if err == io.EOF {
			s.eof = true
		}
		if s.pending.Len() > 0 {
			return nil
		}
		if s.eof {
			return io.EOF
		}
	}
}

func (s *messagesSSE) write(payload string, raw []byte) {
	var meta struct {
		Type  string `json:"type"`
		Index *int   `json:"index"`
	}
	if json.Unmarshal([]byte(payload), &meta) == nil {
		index := 0
		if meta.Index != nil {
			index = *meta.Index
		}
		switch meta.Type {
		case "content_block_start":
			if s.open == nil {
				s.open = map[int]bool{}
			}
			s.open[index] = true
		case "content_block_stop":
			delete(s.open, index)
		case "message_stop":
			if len(s.open) > 0 {
				return
			}
		}
	}
	s.pending.Write(raw)
}

func readEvent(r *bufio.Reader) (payload string, raw []byte, err error) {
	var buf bytes.Buffer
	var data []string
	for {
		line, readErr := r.ReadSlice('\n')
		if len(line) > 0 {
			buf.Write(line)
			trimmed := strings.TrimRight(string(line), "\r\n")
			if trimmed == "" {
				return strings.Join(data, "\n"), append([]byte(nil), buf.Bytes()...), nil
			}
			if rest, ok := strings.CutPrefix(trimmed, "data:"); ok {
				data = append(data, strings.TrimPrefix(rest, " "))
			}
		}
		if readErr != nil {
			if readErr == io.EOF && buf.Len() > 0 {
				return strings.Join(data, "\n"), append([]byte(nil), buf.Bytes()...), io.EOF
			}
			return "", nil, readErr
		}
	}
}
