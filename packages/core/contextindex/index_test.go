package contextindex

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestMatchQueryUsesCJKBigramsAndLatinWords(t *testing.T) {
	if got := MatchQuery("支付重试 flaky test"); got != `"支付" AND "付重" AND "重试" AND "flaky" AND "test"` {
		t.Fatalf("payment query = %s", got)
	}
	if got := MatchQuery("worktree 竞态"); got != `"worktree" AND "竞态"` {
		t.Fatalf("worktree query = %s", got)
	}
	if MatchQuery("  ") != "" {
		t.Fatal("blank query produced a match expression")
	}
	bigrams := CJKBigrams("修复 worktree 竞态出现在 coordinator")
	for _, term := range []string{"竞态", "修复"} {
		if !strings.Contains(bigrams, term) {
			t.Fatalf("bigrams %q missing %s", bigrams, term)
		}
	}
	if strings.Contains(bigrams, "worktree") {
		t.Fatalf("bigrams included latin text: %s", bigrams)
	}
	excerpt := Excerpt("修复 worktree 竞态出现在 coordinator 的锁上", "worktree 竞态", 12)
	if !strings.Contains(excerpt, "竞态") || !strings.Contains(excerpt, "worktree") {
		t.Fatalf("excerpt = %q", excerpt)
	}
}

type stubIndex struct {
	query Query
	hits  []Hit
}

func (s *stubIndex) Upsert(context.Context, Record) error { return nil }
func (s *stubIndex) Search(_ context.Context, q Query) ([]Hit, error) {
	s.query = q
	return s.hits, nil
}
func (s *stubIndex) ReadEvidence(context.Context, EvidenceRef) (string, error) { return "", nil }

func TestRecallToolMissTellsTheModelNotToInventHistory(t *testing.T) {
	tool := RecallTool(&stubIndex{})
	if tool.Tool.Name != ToolName {
		t.Fatalf("tool name %s", tool.Tool.Name)
	}
	out, err := tool.Run(t.Context(), []byte(`{"query":"no such orb history","limit":4}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"found":false,"hits":[],"note":"No matching local Orb record was found. Do not invent history."}`
	if string(raw) != want {
		t.Fatalf("miss = %s", raw)
	}
}

func TestRecallToolPassesKindAndReturnsHits(t *testing.T) {
	idx := &stubIndex{hits: []Hit{{
		Record:  Record{ID: "e1", Kind: KindEntry, Title: "支付重试", Evidence: EvidenceRef{SessionID: "s1"}},
		Snippet: "flaky test",
		Score:   1.25,
	}}}
	out, err := RecallTool(idx).Run(t.Context(), []byte(`{"query":"flaky","kind":"entry","limit":2}`))
	if err != nil {
		t.Fatal(err)
	}
	payload, ok := out.(map[string]any)
	if !ok || payload["found"] != true {
		t.Fatalf("payload %#v", out)
	}
	if idx.query.Text != "flaky" || idx.query.Limit != 2 || len(idx.query.Kinds) != 1 || idx.query.Kinds[0] != KindEntry {
		t.Fatalf("query %+v", idx.query)
	}
	hits, ok := payload["hits"].([]hitView)
	if !ok || len(hits) != 1 || hits[0].ID != "e1" || hits[0].Evidence.SessionID != "s1" {
		t.Fatalf("hits %#v", payload["hits"])
	}
}

func TestRecallToolRejectsAnUnknownKind(t *testing.T) {
	idx := &stubIndex{hits: []Hit{{Record: Record{ID: "should-not-return"}}}}
	out, err := RecallTool(idx).Run(t.Context(), []byte(`{"query":"flaky","kind":"external-log"}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(out)
	if !strings.Contains(string(raw), `"found":false`) || idx.query.Text != "" {
		t.Fatalf("unknown kind searched anyway: %s query=%+v", raw, idx.query)
	}
}

type recordingIndex struct {
	Index
	queries []Query
	result  []Hit
	err     error
}

func (idx *recordingIndex) Search(_ context.Context, q Query) ([]Hit, error) {
	idx.queries = append(idx.queries, q)
	return idx.result, idx.err
}

func TestRecallToolKeepsRequiredSubjectAndSource(t *testing.T) {
	for _, tc := range []struct {
		name  string
		hits  []Hit
		err   error
		count int
	}{
		{"narrow match", []Hit{{Record: Record{ID: "prior", Kind: KindTurn}}}, nil, 2},
		{"narrow miss", nil, nil, 2},
		{"failed", nil, context.Canceled, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			idx := &recordingIndex{result: tc.hits, err: tc.err}
			_, err := RecallTool(idx).Run(t.Context(), []byte(`{"query":"Blue Harbor","detail":"entrance","kind":"turn","limit":2}`))
			if err != tc.err || len(idx.queries) != tc.count {
				t.Fatal(idx.queries, err)
			}
			for i, q := range idx.queries {
				want := []string{"Blue Harbor entrance", "Blue Harbor"}[i]
				if q.Text != want || len(q.Kinds) != 1 || q.Kinds[0] != KindTurn || q.Limit != 2 {
					t.Fatal(q)
				}
			}
		})
	}
}

type timelineIndex struct{ recordingIndex }

func (idx *timelineIndex) Search(_ context.Context, q Query) ([]Hit, error) {
	idx.queries = append(idx.queries, q)
	if len(idx.queries) == 1 {
		return idx.result[1:], nil
	}
	return idx.result, nil
}
func TestAttributedRecallIncludesEarlierVersionWithDifferentDescription(t *testing.T) {
	at := time.Now()
	idx := new(timelineIndex)
	idx.result = []Hit{
		{Record: Record{ID: "old", Kind: KindTurn, UpdatedAt: at}, Snippet: "Moonwhale is docked at North."},
		{Record: Record{ID: "new", Kind: KindTurn, UpdatedAt: at.Add(time.Minute)}, Snippet: "Change Moonwhale's dockyard to South."},
	}
	out, err := RecallTool(idx).Run(t.Context(), []byte(`{"query":"Moonwhale","detail":"dockyard","speaker":"user","kind":"turn","limit":2}`))
	if err != nil || len(idx.queries) != 2 {
		t.Fatal(idx.queries, err)
	}
	q := idx.queries[1]
	if q.Text != "Moonwhale" || q.Order != "earliest" || q.Speaker != "user" || q.Limit != 2 || len(q.Kinds) != 1 || q.Kinds[0] != KindTurn {
		t.Fatal(q)
	}
	hits := out.(map[string]any)["hits"].([]hitView)
	if len(hits) != 2 || hits[0].ID != "old" || hits[1].ID != "new" || hits[0].Updated == "" {
		t.Fatal(hits)
	}
}

func TestRecallToolRequiresAnIndexableSubject(t *testing.T) {
	for _, raw := range []string{
		`{"query":"...","detail":"text"}`, `{"query":"💬","detail":"another"}`, `{"detail":"something"}`, `{"query":" ","detail":"specific"}`,
	} {
		idx := new(recordingIndex)
		out, err := RecallTool(idx).Run(t.Context(), []byte(raw))
		if err != nil || len(idx.queries) != 0 || out.(map[string]any)["found"] != false {
			t.Fatalf("unexpected search %#v %v %v", idx.queries, out, err)
		}
	}
}

func TestExcerptPreservesShortStatementsAndRespectsTheBudget(t *testing.T) {
	const statement = "Caravel opened the new studio after a four-week renovation. The welcoming party was hosted by Dana."
	if got := Excerpt(statement, "Caravel", 60); got != statement {
		t.Fatalf("short turn lost the answer: %q", got)
	}
	for _, term := range []string{"Caravel", "renovation", "Dana"} {
		got := Excerpt(statement, term, 13)
		if !strings.Contains(got, term) || len([]rune(strings.Trim(got, "…"))) != 26 {
			t.Fatalf("excerpt for %s = %q", term, got)
		}
	}
}
