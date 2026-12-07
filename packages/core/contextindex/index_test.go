package contextindex

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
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
