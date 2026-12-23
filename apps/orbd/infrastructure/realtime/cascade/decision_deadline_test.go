package cascade

import (
	"context"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"orb.local/core/llm"
)

type deadlineReviewer struct {
	calls []llm.Request
	last  string
}

func (m *deadlineReviewer) Stream(ctx context.Context, req llm.Request) (<-chan llm.Delta, error) {
	m.calls = append(m.calls, req)
	if len(m.calls) == 1 || m.last == "" {
		return nil, context.DeadlineExceeded
	}
	ch := make(chan llm.Delta, 1)
	ch <- llm.Delta{Done: true, ToolCalls: []llm.ToolCall{{Name: verifyObjectTool, Arguments: m.last}}}
	close(ch)
	return ch, nil
}
func TestDecisionDeadlineCannotSubstituteOrDispatch(t *testing.T) {
	for verdict, want := range map[string]string{"": inferenceDeadline, `{"authority":"unconditional","decision":"accept"}`: "", `{"authority":"unconditional","decision":"wrong_member"}`: wrongMember} {
		m := &deadlineReviewer{last: verdict}
		s := session{provider: &Provider{model: m}}
		sketch := &inkStream{}
		got := s.reviewVerdict(t.Context(), sketch, "Check.", []byte("{}"), nil, nil, editPreview{}, nil)
		if got != want || len(m.calls) != 2 || !reflect.DeepEqual(m.calls[0], m.calls[1]) || sketch.attempted || !sketch.repairAttempted {
			t.Fatal(got, len(m.calls))
		}
	}
}

func TestSelectionRetryPreservesRequestAndScope(t *testing.T) {
	for _, tc := range []struct {
		retry bool
		first llm.Delta
		count int
	}{
		{true, llm.Delta{Err: context.DeadlineExceeded}, 2},
		{false, llm.Delta{Err: context.DeadlineExceeded}, 1},
		{true, llm.Delta{Err: context.Canceled}, 1},
		{true, llm.Delta{Text: "{}", Done: true}, 1},
	} {
		m := &scriptModel{script: [][]llm.Delta{{tc.first}, {{Text: `{"mode":"conversation"}`, Done: true}}}}
		s := session{provider: &Provider{model: m}}
		req := llm.Request{RequireTool: true, Tools: []llm.Tool{{Name: "select_context"}}, Messages: []llm.Message{{Role: "user", Content: "Which one?"}}}
		raw, err := s.selectionProposal(t.Context(), req, tc.retry)
		got := m.requests()
		if len(got) != tc.count || tc.count == 2 && (err != nil || string(raw) != `{"mode":"conversation"}` || !reflect.DeepEqual(got[0], got[1])) {
			t.Fatal(tc, err, len(got))
		}
	}
}

type stalledSelector struct{ calls int }

func (m *stalledSelector) Stream(ctx context.Context, _ llm.Request) (<-chan llm.Delta, error) {
	m.calls++
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestSelectionStallNeverExtendsDeadline(t *testing.T) {
	for _, tc := range []struct {
		budget time.Duration
		allow  bool
		calls  int
	}{
		{decisionTimeout * 2, true, 2},
		{decisionTimeout * 2, false, 1},
		{time.Second, true, 1},
	} {
		synctest.Test(t, func(t *testing.T) {
			m := new(stalledSelector)
			s := session{provider: &Provider{model: m}}
			start := time.Now()
			ctx, cancel := context.WithTimeout(t.Context(), tc.budget)
			defer cancel()
			raw, err := s.selectionProposal(ctx, llm.Request{Tools: []llm.Tool{{Name: "select_context"}}, RequireTool: true}, tc.allow)
			if err != context.DeadlineExceeded || len(raw) > 0 || m.calls != tc.calls || time.Since(start) != min(tc.budget, decisionTimeout) {
				t.Fatal(err, m.calls, time.Since(start))
			}
		})
	}
}
