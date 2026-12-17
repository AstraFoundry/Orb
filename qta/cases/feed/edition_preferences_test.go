package feed

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"orb.local/core/domain"
	"orb.local/core/editorial"
	"orb.local/core/llm"
	contract "orb.local/core/surface"
	"orb.local/orbd/infrastructure/store"
	"orb.local/orbd/infrastructure/surface"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

type editionWriter struct {
	calls    int
	request  string
	evidence string
}

func (w *editionWriter) Stream(_ context.Context, r llm.Request) (<-chan llm.Delta, error) {
	if len(r.Tools) != 0 || len(r.Messages) != 2 {
		return nil, editorial.ErrInvalid
	}
	w.calls++
	w.request = r.Messages[1].Content
	topic := "network"
	if strings.Contains(w.request, `"value":"astronomy"`) {
		topic = "astronomy"
	}
	data, err := json.Marshal(surface.Observation{Subject: fmt.Sprint(w.calls), Topic: topic, Title: topic + " update", Summary: "Two observatories share a new link.", Quote: w.evidence, Analysis: "Observations can travel directly.", Why: "The delay may change.", Limit: "No measurements yet.", Relation: "bridge", Alt: "A link connects the observatories."})
	if err != nil {
		return nil, err
	}
	ch := make(chan llm.Delta, 1)
	ch <- llm.Delta{Text: string(data), Done: true}
	close(ch)
	return ch, nil
}

// Scene: A reader discovers a subject, votes, discusses it and changes direction.
// Goal: Carry reviewed preferences through the reader API, SQLite and real publication.
// Flow:
// 1. Configure one source, read and vote. Expected: the next model input includes the vote.
// 2. Discuss a change, approve it and restart. Expected: only approved instructions leave the journal.
// 3. Undo, forget and reset. Expected: no stale feedback or restored access.
// Value: A private discussion cannot silently become a long-term instruction.
func TestEditionPreferences(t *testing.T) {
	catalog.Bind(t, "feed.edition-preferences")
	qt.Step(t, "Configure one source, read and vote.")
	dir := t.TempDir()
	var db *store.Store
	var server surface.Server
	server.Token = rand.Text()
	open := func() {
		var err error
		db, err = store.Open(dir)
		qt.NoError(t, "open journal", err)
		if err != nil {
			t.FailNow()
		}
		server.Store, err = surface.NewStore(dir, surface.StoreOptions{Journal: db})
		qt.NoError(t, "open reader", err)
	}
	open()
	t.Cleanup(func() { qt.NoError(t, "close journal", db.Close()) })
	call := func(method, path string, body, out any, status int) {
		t.Helper()
		data, err := json.Marshal(body)
		qt.NoError(t, "encode reader command", err)
		req := httptest.NewRequest(method, "/surface/"+path, bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+server.Token)
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		server.ServeHTTP(res, req)
		qt.Equal(t, path+" response", res.Code, status)
		if res.Code != status {
			t.FailNow()
		}
		if out != nil {
			qt.NoError(t, "decode "+path, json.Unmarshal(res.Body.Bytes(), out))
		}
	}
	const src = "https://example.org/observatory"
	p := editorial.Defaults()
	p.Sources = []string{src}
	p.Instructions = "- style: brief"
	save := func() {
		var next editorial.Profile
		call("PUT", "feed/preferences", p, &next, http.StatusOK)
		p = next
	}
	page := func() editorial.Page {
		var result editorial.Page
		call("GET", "feed/stories?mode=for-you", nil, &result, http.StatusOK)
		return result
	}
	save()
	writer := &editionWriter{}
	run := func() {
		writer.evidence = fmt.Sprintf("The observatories report a new link on visit %d.", writer.calls+1)
		research := surface.Research{Store: server.Store, Model: writer, Language: func() string { return "en" }, Fetch: func(_ context.Context, url string) (string, error) {
			qt.Equal(t, "permitted source", url, src)
			return writer.evidence, nil
		}}
		before := writer.calls
		for range 2 {
			qt.NoError(t, "scan", research.Scan(t.Context()))
		}
		qt.Equal(t, "single generation per interval", writer.calls, before+1)
		qt.True(t, "private text excluded", !strings.Contains(writer.request, "thread-only"))
	}
	run()
	first := page()
	qt.Equal(t, "first edition outcome", first.Edition.Outcome, "published")
	if len(first.Stories) != 1 {
		t.Fatal("expected one illustrated article")
	}
	st := first.Stories[0]
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(st.Preview.Small, "data:image/jpeg;base64,"))
	qt.NoError(t, "decode cover", err)
	_, err = jpeg.Decode(bytes.NewReader(raw))
	qt.NoError(t, "inspect rendition", err)
	vote := editorial.Vote{Value: 1, RequestID: "vote"}
	path := "posts/" + st.ID + "/vote"
	var f editorial.Feedback
	call("PUT", path, vote, &f, 200)
	votedAt := f.VotedAt
	call("PUT", path, vote, &f, 200)
	qt.True(t, "stable vote time", !votedAt.IsZero() && votedAt.Equal(f.VotedAt))
	qt.Equal(t, "one signal", len(page().Signals), 1)
	qt.Step(t, "Discuss a change, approve it and restart.")
	const input = "Please follow astronomy for two weeks"
	target := surface.Target{Kind: contract.Post, ID: st.ID}
	for _, text := range []string{"thread-only", input} {
		_, err = server.Store.AddComment(target, domain.FeedComment{Role: domain.CommentHuman, Text: text}, contract.AddCommentOptions{})
		qt.NoError(t, "post comment", err)
	}
	p.Action = "refresh"
	save()
	run()
	qt.True(t, "ordinary discussion stays local to the thread", !strings.Contains(writer.request, "astronomy") && strings.Contains(writer.request, `"network":`))
	stale := p
	draft, _, err := editorial.Draft([]editorial.ProposedChange{{Kind: "focus", Value: "astronomy", Days: 14}}, time.Now())
	qt.NoError(t, "draft reader preference", err)
	p.Instructions += "\n" + draft
	p.Action = "refresh"
	save()
	call("PUT", "feed/preferences", stale, nil, 409)
	qt.NoError(t, "close before restart", db.Close())
	open()
	run()
	next := page()
	qt.Equal(t, "new selection persisted", next.Profile.Instructions, p.Instructions)
	qt.True(t, "new model instructions visible", strings.Contains(writer.request, `"value":"astronomy"`) && strings.Contains(writer.request, `"until"`))
	if len(next.Stories) != 3 {
		t.Fatal("lost a published edition")
	}
	qt.Equal(t, "reviewed focus reaches top", next.Stories[0].Topic, "astronomy")
	qt.Step(t, "Undo, forget and reset.")
	p.Action = "undo"
	save()
	qt.Equal(t, "undo restored writing rule", p.Instructions, "- style: brief")
	p.Action = "forget"
	save()
	qt.True(t, "forget purges versions but keeps reading grants", len(p.History) == 0 && p.Instructions == "" && p.Allows(src))
	var reset editorial.Profile
	call("PUT", "feed/preferences?reset=1", p, &reset, 200)
	qt.Equal(t, "access revoked", len(page().Stories), 0)
	reset.Sources = []string{src}
	p = reset
	save()
	call("PUT", path, vote, nil, 409)
	qt.Equal(t, "no feedback resurrected", len(page().Signals), 0)
}
