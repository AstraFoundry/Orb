//go:build linux && orbbench

package cascade

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"orb.local/core/llm"
	models "orb.local/orbd/infrastructure/llm"
)

type draftCredential string

func (d draftCredential) Lookup(context.Context, string) (string, error) { return string(d), nil }

// Evaluate the proposal checker separately on recorded editor states.
// Only use disposable material cleared for the configured provider. This
// test never controls a desktop, writes a file or marks a task successful.
func TestReviewRecordedDraft(t *testing.T) {
	if os.Getenv("ORB_REVIEW_RECORDINGS") != "1" {
		t.Skip("requires approved recordings on stdin")
	}
	in := bufio.NewScanner(os.Stdin)
	if !in.Scan() || strings.TrimSpace(in.Text()) == "" {
		t.Fatal("credential required")
	}
	registry, err := models.NewRegistry([]llm.Profile{{ID: "deepseek", Kind: llm.OpenAICompatible, BaseURL: "https://api.deepseek.com", Model: "deepseek-flash", KeyRef: "brain/deepseek"}}, draftCredential(strings.TrimSpace(in.Text())), nil)
	if err != nil {
		t.Fatal("registry")
	}
	model, err := registry.Model("deepseek")
	if err != nil {
		t.Fatal("model")
	}
	s := &session{provider: &Provider{model: model}}
	count := 0
	for in.Scan() {
		var input struct{ Request, Before, After string }
		if json.Unmarshal(in.Bytes(), &input) != nil || input.Request == "" {
			t.Fatal("recording")
		}
		rows := strings.Split(input.Before, "\n")
		after := strings.Split(input.After, "\n")
		if len(rows) != len(after) {
			t.Fatal("incompatible layout")
		}
		v := &editorView{field: planField{Value: input.Before}}
		draft := map[string]string{}
		for i, old := range rows {
			if strings.TrimSpace(old) != "" && strings.Index(input.Before, old) == strings.LastIndex(input.Before, old) {
				v.Lines.Choices = append(v.Lines.Choices, lineChoice{old})
			}
			if old != after[i] {
				draft[fmt.Sprintf("L%d", i+1)] = after[i]
			}
		}
		data, _ := json.Marshal(map[string]any{"op": planOp, "draft": draft})
		p, why := v.prepare(llm.ToolCall{ID: "recorded", Name: "computer_step", Arguments: string(data)}, desktopRounds)
		if p == nil {
			t.Fatal(why)
		}
		start := time.Now()
		revised, decision := s.reviewRewrite(t.Context(), input.Request, v, p)
		status := "unchanged"
		if revised == nil {
			status = "withheld"
		} else if revised != p {
			t.Fatal("review changed proposal")
		}
		count++
		fmt.Println("DECISION", count, status, decision, time.Since(start).Milliseconds())
	}
	if in.Err() != nil || count == 0 {
		t.Fatal("missing records")
	}
}
