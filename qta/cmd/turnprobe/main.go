//go:build orbqta

// Command turnprobe exposes the real cascade state machine to a synthetic
// model and a disposable external host. It never loads the user's profile.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"orb.local/core/application/fakes"
	"orb.local/core/llm"
	"orb.local/core/realtime"
	"orb.local/orbd/infrastructure/realtime/cascade"
)

type query struct {
	tools   []string
	schemas map[string]map[string]any
	answer  chan llm.Delta
}

type model chan query

func (m model) Stream(ctx context.Context, req llm.Request) (<-chan llm.Delta, error) {
	q := query{schemas: make(map[string]map[string]any), tools: []string{}, answer: make(chan llm.Delta, 1)}
	for _, tool := range req.Tools {
		q.tools = append(q.tools, tool.Name)
		q.schemas[tool.Name] = tool.Parameters
	}
	select {
	case m <- q:
		return q.answer, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

type input struct {
	Kind string          `json:"kind"`
	Text string          `json:"text"`
	Call string          `json:"call"`
	Args json.RawMessage `json:"args"`
}

func run(ctx context.Context, reader io.Reader, writer io.Writer) error {
	lines := bufio.NewScanner(reader)
	lines.Buffer(nil, 128<<10)
	output := json.NewEncoder(writer)
	read := func(kind string) (input, error) {
		var msg input
		if !lines.Scan() {
			if lines.Err() != nil {
				return msg, lines.Err()
			}
			return msg, io.EOF
		}
		if json.Unmarshal(lines.Bytes(), &msg) != nil || msg.Kind != kind {
			return msg, errors.New("unexpected turnprobe input")
		}
		return msg, nil
	}
	m := make(model)
	p := cascade.NewCustom(m, &fakes.Hearing{}, &fakes.Speech{})
	defer p.Close()
	// Tools only produce proposals for the external observer. No native
	// desktop adapter, live app or approval is attached to this session.
	session, err := p.Open(ctx, realtime.Config{Language: "en", TextOnly: true, Tools: []realtime.Tool{
		{Name: realtime.AnnotateScreen}, {Name: realtime.ToolSpawnThinking}, {Name: "computer_step"},
	}})
	if err != nil {
		return err
	}
	defer session.Close()
	serial := 0
	for {
		start, err := read("user")
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if start.Text == "" {
			return errors.New("empty user input")
		}
		if err := session.SendText(start.Text); err != nil {
			return err
		}
	turn:
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case q := <-m:
				if err := output.Encode(map[string]any{"kind": "model", "tools": q.tools, "schemas": q.schemas}); err != nil {
					return err
				}
				reply, err := read("model")
				if err != nil {
					return err
				}
				delta := llm.Delta{Text: reply.Text, Done: true}
				if reply.Call != "" {
					serial++
					delta.ToolCalls = []llm.ToolCall{{ID: fmt.Sprintf("probe-%d", serial), Name: reply.Call, Arguments: string(reply.Args)}}
				}
				q.answer <- delta
				close(q.answer)
			case e, ok := <-session.Events():
				if !ok {
					return io.ErrUnexpectedEOF
				}
				switch e.Kind {
				case realtime.ResponseText:
					if err := output.Encode(map[string]any{"kind": "text", "text": e.Text}); err != nil {
						return err
					}
				case realtime.ToolCall:
					proposal := map[string]any{"kind": "tool", "tool": e.Tool, "args": json.RawMessage(e.Arguments), "replace": e.PriorInk != ""}
					if e.Tool == "computer_step" {
						proposal["requested_app"] = e.RequestedApp
						proposal["expected_app"] = e.ExpectedApp
						proposal["continue_app"] = e.ContinueApp
					}
					if err := output.Encode(proposal); err != nil {
						return err
					}
					receipt, err := read("receipt")
					if err != nil {
						return err
					}
					if err := session.RespondTool(e.CallID, string(receipt.Args)); err != nil {
						return err
					}
				case realtime.ResponseDone:
					if err := output.Encode(map[string]any{"kind": "done", "interrupted": e.Interrupted}); err != nil {
						return err
					}
					break turn
				}
			}
		}
	}
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := run(ctx, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "turnprobe session failed")
		os.Exit(1)
	}
}
