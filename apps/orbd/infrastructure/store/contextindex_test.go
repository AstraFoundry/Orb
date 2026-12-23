package store

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"orb.local/core/contextindex"
	"orb.local/core/domain"
)

func TestContextIndexBilingualSearchEvidenceAndLatency(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s := openTest(t, dir)
	var version int
	if err := s.db.QueryRow(`SELECT version FROM schema_migrations WHERE version = 4`).Scan(&version); err != nil || version != 4 {
		t.Fatalf("migration 004 = %d, %v", version, err)
	}
	var ddl string
	if err := s.db.QueryRow(`SELECT sql FROM sqlite_master WHERE name = 'context_fts'`).Scan(&ddl); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ddl, "unicode61") || !strings.Contains(ddl, "cjk") {
		t.Fatalf("fts ddl = %s", ddl)
	}
	if err := s.Upsert(ctx, contextindex.Record{}); err == nil {
		t.Fatal("accepted an empty record id")
	}

	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	if err := s.AppendEntry("s-pay", domain.Entry{Seq: 4, At: at, Kind: domain.EntryAgent, Text: "checkout retried the flaky test"}); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEntry("s-pay", domain.Entry{Seq: 5, At: at, Kind: domain.EntryAgent, Text: "retry loop in payment"}); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEntry("s-pay", domain.Entry{Seq: 9, At: at, Kind: domain.EntryAgent, Text: "unrelated later entry"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveTurn(domain.Turn{ID: "turn-race", Speaker: domain.SpeakerUser, Text: "worktree 竞态让测试卡住", Done: true, At: at}); err != nil {
		t.Fatal(err)
	}

	records := []contextindex.Record{
		{
			ID: "pay-entry", Kind: contextindex.KindEntry, Title: "支付重试",
			Body: "checkout 支付重试会变成 flaky test，需要看 payment retry",
			Evidence: contextindex.EvidenceRef{
				GoalID: "g-pay", SessionID: "s-pay", EntryStart: 4, EntryEnd: 6,
				FilePaths: []string{"checkout.go", "payment.go"},
			},
			UpdatedAt: at,
		},
		{
			ID: "pay-noise", Kind: contextindex.KindTurn, Title: "watch heartbeat",
			Body:  strings.Repeat("支付重试 flaky test ", 12) + "routine watch heartbeat status",
			Noise: true, Evidence: contextindex.EvidenceRef{GoalID: "g-pay", SessionID: "s-noise"},
			UpdatedAt: at.Add(time.Minute),
		},
		{
			ID: "race-tool", Kind: contextindex.KindTool, Title: "worktree lock",
			Body:      "修复 worktree 竞态出现在 coordinator 的锁上",
			Evidence:  contextindex.EvidenceRef{SessionID: "s-race", FilePaths: []string{"coordinator.go"}},
			UpdatedAt: at,
		},
		{
			ID: "goal-pay", Kind: contextindex.KindGoal, Title: "支付稳定性",
			Body: "把支付重试从发布清单里拆出去", Evidence: contextindex.EvidenceRef{GoalID: "g-pay"},
			UpdatedAt: at,
		},
		{
			ID: "post-1", Kind: contextindex.KindPost, Title: "支付重试结论",
			Body: "checkout retry landed", Evidence: contextindex.EvidenceRef{GoalID: "g-pay", PostID: "p1"},
			UpdatedAt: at,
		},
		{
			ID: "comment-1", Kind: contextindex.KindComment, Body: "the flaky test is gone",
			Evidence: contextindex.EvidenceRef{PostID: "p1"}, UpdatedAt: at.Add(time.Second),
		},
		{
			ID: "turn-race", Kind: contextindex.KindTurn, Title: "竞态",
			Body: "STALE INDEX BODY", Evidence: contextindex.EvidenceRef{GoalID: "g-race"},
			UpdatedAt: at,
		},
		{
			ID: "other", Kind: contextindex.KindDiff, Title: "docs", Body: "friday deploy checklist for docs",
			Evidence: contextindex.EvidenceRef{FilePaths: []string{"README.md"}}, UpdatedAt: at,
		},
	}
	for _, rec := range records {
		if err := s.Upsert(ctx, rec); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 200; i++ {
		body := fmt.Sprintf("deploy note %d cache warmup queue observation", i)
		if i%2 == 0 {
			body = fmt.Sprintf("后台编译观察 %d 队列长度上升", i)
		}
		if err := s.Upsert(ctx, contextindex.Record{
			ID: fmt.Sprintf("filler-%d", i), Kind: contextindex.KindEntry,
			Title: fmt.Sprintf("note %d", i), Body: body,
			Evidence:  contextindex.EvidenceRef{SessionID: "filler"},
			UpdatedAt: at.Add(time.Duration(i) * time.Second),
		}); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := s.Search(ctx, contextindex.Query{Text: "支付重试 flaky test", Limit: 5}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	hits, err := s.Search(ctx, contextindex.Query{Text: "支付重试 flaky test", Limit: 5})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if elapsed > 50*time.Millisecond {
		t.Fatalf("search took %s", elapsed)
	}
	t.Logf("search %s", elapsed)
	if len(hits) < 2 || hits[0].Record.ID != "pay-entry" || !hits[1].Record.Noise {
		t.Fatalf("noise outranked the payment entry: %+v", hitIDs(hits))
	}
	if !strings.Contains(hits[0].Snippet, "flaky") && !strings.Contains(hits[0].Snippet, "支付") {
		t.Fatalf("snippet = %q", hits[0].Snippet)
	}
	ev := hits[0].Record.Evidence
	if ev.SessionID != "s-pay" || ev.EntryStart != 4 || ev.EntryEnd != 6 || len(ev.FilePaths) != 2 || ev.FilePaths[0] != "checkout.go" {
		t.Fatalf("evidence %+v", ev)
	}

	raced, err := s.Search(ctx, contextindex.Query{Text: "worktree 竞态"})
	if err != nil {
		t.Fatal(err)
	}
	if len(raced) != 1 || raced[0].Record.ID != "race-tool" || !strings.Contains(raced[0].Snippet, "竞态") {
		t.Fatalf("worktree hits %+v snippet %q", hitIDs(raced), firstSnippet(raced))
	}
	scoped, err := s.Search(ctx, contextindex.Query{Text: "worktree 竞态", SessionID: "s-pay"})
	if err != nil || len(scoped) != 0 {
		t.Fatalf("session filter %+v %v", hitIDs(scoped), err)
	}
	entriesOnly, err := s.Search(ctx, contextindex.Query{Text: "支付重试 flaky test", Kinds: []contextindex.RecordKind{contextindex.KindEntry}})
	if err != nil || len(entriesOnly) != 1 || entriesOnly[0].Record.ID != "pay-entry" {
		t.Fatalf("kind filter %+v %v", hitIDs(entriesOnly), err)
	}
	miss, err := s.Search(ctx, contextindex.Query{Text: "xyzzy plugh"})
	if err != nil || len(miss) != 0 {
		t.Fatalf("miss %+v %v", hitIDs(miss), err)
	}
	blank, err := s.Search(ctx, contextindex.Query{Text: "   "})
	if err != nil || len(blank) != 0 {
		t.Fatalf("blank %+v %v", hitIDs(blank), err)
	}

	span, err := s.ReadEvidence(ctx, contextindex.EvidenceRef{SessionID: "s-pay", EntryStart: 4, EntryEnd: 6})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(span, "checkout retried the flaky test") || !strings.Contains(span, "retry loop in payment") || strings.Contains(span, "unrelated later entry") {
		t.Fatalf("span = %q", span)
	}
	absent, err := s.ReadEvidence(ctx, contextindex.EvidenceRef{SessionID: "missing", EntryStart: 1, EntryEnd: 3})
	if err != nil || absent != "" {
		t.Fatalf("missing evidence %q %v", absent, err)
	}
	post, err := s.ReadEvidence(ctx, contextindex.EvidenceRef{PostID: "p1"})
	if err != nil || !strings.Contains(post, "checkout retry landed") || !strings.Contains(post, "the flaky test is gone") {
		t.Fatalf("post = %q %v", post, err)
	}
	goal, err := s.ReadEvidence(ctx, contextindex.EvidenceRef{GoalID: "g-race"})
	if err != nil || !strings.Contains(goal, "worktree 竞态让测试卡住") || strings.Contains(goal, "STALE INDEX BODY") {
		t.Fatalf("goal evidence = %q %v", goal, err)
	}

	again, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = again.Close() })
	persisted, err := again.Search(ctx, contextindex.Query{Text: "worktree 竞态", Limit: 1})
	if err != nil || len(persisted) != 1 || persisted[0].Record.ID != "race-tool" {
		t.Fatalf("reopened hits %+v %v", hitIDs(persisted), err)
	}
	revised := records[2]
	revised.Body = "修复 worktree 竞态已经消除"
	if err := s.Upsert(ctx, revised); err != nil {
		t.Fatal(err)
	}
	replaced, err := s.Search(ctx, contextindex.Query{Text: "worktree 竞态"})
	if err != nil || len(replaced) != 1 || !strings.Contains(replaced[0].Record.Body, "已经消除") {
		t.Fatalf("updated hits %+v %v", hitIDs(replaced), err)
	}
}

func hitIDs(hits []contextindex.Hit) []string {
	ids := make([]string, len(hits))
	for i, hit := range hits {
		ids[i] = hit.Record.ID
	}
	return ids
}

func firstSnippet(hits []contextindex.Hit) string {
	if len(hits) == 0 {
		return ""
	}
	return hits[0].Snippet
}

func TestConversationScopeBeforeLimit(t *testing.T) {
	s := openTest(t, t.TempDir())
	ctx := t.Context()
	at := time.Date(2026, 4, 1, 1, 2, 3, 0, time.UTC)
	entries := []contextindex.Record{
		{ID: "updated", Title: "user", Body: "The new Elmrail collection point is Barley", UpdatedAt: at.Add(time.Nanosecond)},
		{ID: "original", Title: "user", Body: "When this project began the Elmrail pickup point was Bailey", UpdatedAt: at},
		{ID: "false", Title: "orb", Body: "Elmrail is Byron", UpdatedAt: at.Add(time.Hour)},
	}
	for _, r := range entries {
		r.Kind = contextindex.KindTurn
		if err := s.Upsert(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 30; i++ {
		if err := s.Upsert(ctx, contextindex.Record{ID: fmt.Sprint(i), Kind: contextindex.KindTurn, Title: "orb", Body: "Elmrail", UpdatedAt: at.Add(-time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	q := contextindex.Query{Kinds: []contextindex.RecordKind{contextindex.KindTurn}, Text: "Elmrail", Speaker: "user", Limit: 1}
	for order, want := range map[string]string{"earliest": "original", "latest": "updated"} {
		q.Order = order
		got, err := s.Search(ctx, q)
		if err != nil || len(got) != 1 || got[0].Record.ID != want {
			t.Fatalf("%s %v %v", order, got, err)
		}
	}
	q.Speaker = "orb"
	hits, err := s.Search(ctx, q)
	if err != nil || len(hits) != 1 || hits[0].Record.Title != "orb" {
		t.Fatal(hits, err)
	}
	q.Kinds = nil
	if _, err := s.Search(ctx, q); err == nil {
		t.Error("conversation order admitted without a turn scope")
	}
}

// A conversation label can be the name of a topic too. Speaker metadata
// alone is never a statement about that topic, even on old database rows.
func TestTurnEvidenceMustMatchTheUtterance(t *testing.T) {
	ctx := t.Context()
	s := openTest(t, t.TempDir())
	add := func(id string, kind contextindex.RecordKind, title, text string) {
		t.Helper()
		if err := s.Upsert(ctx, contextindex.Record{ID: id, Kind: kind, Title: title, Body: text}); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 7 {
		add(fmt.Sprint(i), contextindex.KindTurn, string(domain.SpeakerOrb), "Noted.")
	}
	add("question", contextindex.KindTurn, string(domain.SpeakerUser), "Search our earlier Orb conversations for the visiting speaker.")
	add("statement", contextindex.KindTurn, string(domain.SpeakerUser), "The visiting speaker came from Westhaven.")
	// Existing installations have the role duplicated in the FTS title.
	// Leave some legacy rows in place next to the new body-only rows.
	if _, err := s.db.Exec(`UPDATE context_fts SET title = 'orb' WHERE rowid IN
		(SELECT rowid FROM context_records WHERE id IN ('0','1','2'))`); err != nil {
		t.Fatal(err)
	}
	for _, kinds := range [][]contextindex.RecordKind{{contextindex.KindTurn}, nil, {contextindex.KindEntry, contextindex.KindTurn}} {
		hits, err := s.Search(ctx, contextindex.Query{Text: "Orb", Kinds: kinds})
		if err != nil || len(hits) != 1 || hits[0].Record.ID != "question" {
			t.Fatalf("role leaked into topic search %v: %v %v", kinds, hitIDs(hits), err)
		}
		if hits[0].Record.Title != string(domain.SpeakerUser) || hits[0].Snippet != hits[0].Record.Body {
			t.Fatal("speaker and utterance were not separated", hits[0])
		}
	}
	add("title", contextindex.KindEntry, "Orb", "Release notes.")
	add("quote", contextindex.KindTurn, string(domain.SpeakerOrb), "The Orb release notes are ready.")
	for _, tc := range []struct {
		q    contextindex.Query
		want string
	}{
		{contextindex.Query{Text: "Orb", Kinds: []contextindex.RecordKind{contextindex.KindTurn}, Speaker: "orb", Order: "earliest", Limit: 1}, "quote"},
		{contextindex.Query{Text: "user Westhaven"}, ""},
		{contextindex.Query{Text: "Orb", Kinds: []contextindex.RecordKind{contextindex.KindEntry}}, "title"},
	} {
		hits, err := s.Search(ctx, tc.q)
		if err != nil || tc.want == "" && len(hits) != 0 || tc.want != "" && (len(hits) != 1 || hits[0].Record.ID != tc.want) {
			t.Fatalf("query %v: hits %v, err %v", tc.q, hitIDs(hits), err)
		}
	}
}

func TestRecallFullDetailPageRetainsOrderedVersions(t *testing.T) {
	s := openTest(t, t.TempDir())
	ctx := t.Context()
	at := time.Date(2026, 2, 20, 10, 0, 0, 0, time.UTC)
	add := func(id, speaker, text string) {
		t.Helper()
		at = at.Add(time.Second)
		if err := s.Upsert(ctx, contextindex.Record{ID: id, Kind: contextindex.KindTurn, Title: speaker, Body: text, UpdatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	add("another facility", "user", "Copper Lake delivery point for packages is Eastbay.")
	add("guess", "orb", "Copper Ridge delivery point for packages is Pinkbank.")
	add("first", "user", "At Copper Ridge leave packages at the library.")
	for i := range 12 {
		add(fmt.Sprint(i), "user", fmt.Sprintf("Copper Ridge delivery point for packages now uses gate %d.", i))
	}
	add("last", "user", "At Copper Ridge drop parcels off at the depot.")
	for order, want := range map[string]string{"earliest": "library", "latest": "depot"} {
		args := fmt.Sprintf(`{"query":"Copper Ridge","kind":"turn","speaker":"user","order":"%s","detail":"delivery point packages","limit":4}`, order)
		result, err := contextindex.RecallTool(s).Run(ctx, []byte(args))
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(result)
		var evidence struct{ Hits []struct{ Snippet string } }
		if err != nil || json.Unmarshal(raw, &evidence) != nil || len(evidence.Hits) != 4 || !strings.Contains(evidence.Hits[0].Snippet, want) ||
			!strings.Contains(string(raw), "gate") || strings.Contains(string(raw), "Pinkbank") || strings.Contains(string(raw), "Eastbay") {
			t.Fatalf("%s timeline: %s", order, raw)
		}
	}
}

func TestRecallRelevanceIncludesStatementWhenOnlyQuestionMatchesClue(t *testing.T) {
	s := openTest(t, t.TempDir())
	ctx := t.Context()
	for i, statement := range []string{
		"The Oriole Bay expedition sailed aboard Crestfall.",
		"The Oriole Rock expedition chartered a vessel called Starlight.",
		"What vessel did we charter for Oriole Bay?",
	} {
		if err := s.Upsert(ctx, contextindex.Record{ID: fmt.Sprint(i), Kind: contextindex.KindTurn, Title: "user", Body: statement, UpdatedAt: time.Unix(int64(100+i), 0)}); err != nil {
			t.Fatal(err)
		}
	}
	result, err := contextindex.RecallTool(s).Run(ctx, []byte(`{"kind":"turn","query":"Oriole Bay","detail":"vessel charter","limit":2}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(result)
	var evidence struct{ Hits []struct{ Snippet string } }
	if err != nil || json.Unmarshal(raw, &evidence) != nil || len(evidence.Hits) != 2 || !strings.Contains(string(raw), "Crestfall") || !strings.Contains(string(raw), "What vessel") || strings.Contains(string(raw), "Starlight") {
		t.Fatalf("incomplete or unscoped evidence %s", raw)
	}
}
