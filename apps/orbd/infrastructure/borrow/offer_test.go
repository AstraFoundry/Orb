package borrow

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"orb.local/core/domain"
	contract "orb.local/core/surface"
	"orb.local/orbd/infrastructure/surface"
)

type hiddenLog struct{ body string }

func (h *hiddenLog) AppendHidden(ctx context.Context, body string) error {
	h.body = body
	return nil
}

func TestEligibleOffersSkipsBorrowedConflictAndDeclined(t *testing.T) {
	items := []domain.Borrowable{
		{ID: "mcp:claude:context7", Origin: "claude", Kind: domain.BorrowMCP, Name: "context7"},
		{ID: "mcp:claude:dup", Origin: "claude", Kind: domain.BorrowMCP, Name: "context7", Conflict: "mcp:claude:context7"},
		{ID: "skill:claude:owned", Origin: "claude", Kind: domain.BorrowSkill, Name: "owned", Borrowed: true},
		{ID: "mcp:codex:deepwiki", Origin: "codex", Kind: domain.BorrowMCP, Name: "deepwiki"},
		{ID: "mcp::orphan", Kind: domain.BorrowMCP, Name: "orphan"},
	}
	got := eligibleOffers(items, map[string]bool{"mcp:codex:deepwiki": true})
	if len(got) != 1 || len(got["claude"]) != 1 || got["claude"][0].ID != "mcp:claude:context7" {
		t.Fatalf("offers = %+v", got)
	}
}

func TestInheritCopy(t *testing.T) {
	items := []domain.Borrowable{
		{Kind: domain.BorrowMCP, Name: "context7", Origin: "claude"},
		{Kind: domain.BorrowMCP, Name: "Context7", Origin: "codex"},
		{Kind: domain.BorrowSkill, Name: "frontend-design", Origin: "agents"},
		{Kind: domain.BorrowSkill, Name: "a"},
		{Kind: domain.BorrowSkill, Name: "b"},
		{Kind: domain.BorrowSkill, Name: "c"},
		{Kind: domain.BorrowSkill, Name: "d"},
		{Kind: domain.BorrowRule, Name: "CLAUDE"},
	}
	shown := dedupeBorrowables(items)
	body, err := inheritDocument("zh-Hans", shown)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, want := range []string{
		`topic="inherit:all"`, `kind="idea"`, `rank="quiet"`,
		"把你在其他助手里配好的 1 个连接器、5 个技能、1 条指令带过来？",
		"共享技能文件夹 ~/.agents/skills",
		`title="连接器"`, `title="技能"`, `title="指令"`,
		">context7</code>", ">CLAUDE</code>", ">a</code>", ">d</code>", ">+1</code>",
		`id="inherit"`, `recommend="bring"`, `value="bring"`, "继承过来", `value="later"`, "暂不",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, ">frontend-design</code>") {
		t.Fatalf("long list was not collapsed:\n%s", text)
	}
	if strings.Contains(text, `>agents</code>`) {
		t.Fatalf("shared folder named as an agent:\n%s", text)
	}
	if doneText("en", 1, 1, 1) != "Done: 1 connector, 1 skill, your instructions." {
		t.Fatal(doneText("en", 1, 1, 1))
	}
	if doneText("zh-Hans", 3, 2, 1) != "好了：3 个连接器，2 个技能，你的指令。" {
		t.Fatal(doneText("zh-Hans", 3, 2, 1))
	}
}

func TestInheritanceOfferBringAndLater(t *testing.T) {
	home := t.TempDir()
	data := t.TempDir()
	writeFile(t, filepath.Join(home, ".claude.json"), `{
		"mcpServers": {"context7": {"command": "npx", "args": ["-y", "context7"]}}
	}`)
	writeFile(t, filepath.Join(home, ".claude", "skills", "frontend-design", "SKILL.md"), "Design the interface.")
	writeFile(t, filepath.Join(home, ".claude", "CLAUDE.md"), "Use context7 for docs.")
	writeFile(t, filepath.Join(home, ".codex", "config.toml"), "[mcp_servers.deepwiki]\nurl = \"https://mcp.deepwiki.com/mcp\"\n")
	writeFile(t, filepath.Join(home, ".agents", "skills", "shared-skill", "SKILL.md"), "From the shared folder.")

	store, err := surface.NewStore(t.TempDir(), surface.StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	old, err := contract.Serialize(contract.Document{Kind: contract.Post, Attrs: map[string]string{
		"version": "1", "topic": "inherit:claude", "kind": string(domain.PostIdea), "rank": string(domain.FeedSpeak),
	}, Blocks: []contract.Block{
		{Tag: "headline", Text: "Old offer"},
		{Tag: "ask", ID: inheritAskID, Children: []contract.Block{
			{Tag: "option", Attrs: map[string]string{"value": "bring"}, Text: "Bring it over"},
			{Tag: "option", Attrs: map[string]string{"value": "later"}, Text: "Not now"},
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.PutTopicPost("inherit:claude", old, ""); err != nil {
		t.Fatal(err)
	}
	hidden := &hiddenLog{}
	offer := &Offer{
		Scanner:  &Scanner{Home: home, DataDir: data},
		Surfaces: store,
		Language: func() string { return "en" },
		AgentName: func(id domain.AgentID) string {
			return map[domain.AgentID]string{"claude": "Claude Code", "codex": "Codex"}[id]
		},
		Instructions: hidden,
	}
	ctx := context.Background()
	if err := offer.Publish(ctx); err != nil {
		t.Fatal(err)
	}
	if err := offer.Publish(ctx); err != nil {
		t.Fatal(err)
	}
	posts, err := store.List(contract.Post)
	if err != nil {
		t.Fatal(err)
	}
	if len(posts) != 2 {
		t.Fatalf("posts = %+v", posts)
	}
	retired, err := store.PostByTopic("inherit:claude")
	if err != nil {
		t.Fatal(err)
	}
	if retired.Answers[inheritAskID].Status != contract.AnswerSettled || retired.Answers[inheritAskID].Value != "later" {
		t.Fatalf("old offer = %+v", retired.Answers[inheritAskID])
	}
	merged, err := store.PostByTopic("inherit:all")
	if err != nil {
		t.Fatal(err)
	}
	text := mustText(t, merged.Document)
	for _, want := range []string{
		`topic="inherit:all"`, `rank="quiet"`,
		"Bring over the 2 connectors and 2 skills and 1 instruction you set up in other assistants?",
		"shared skills folder ~/.agents/skills",
		`title="Connectors"`, `title="Skills"`, `title="Instructions"`,
		">context7</code>", ">deepwiki</code>", ">frontend-design</code>", ">shared-skill</code>", ">CLAUDE</code>",
		`recommend="bring"`, "Bring it over", "Not now",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, ">agents</code>") {
		t.Fatalf("named the shared folder as an agent:\n%s", text)
	}
	if err := offer.Answer(ctx, "all", "bring"); err != nil {
		t.Fatal(err)
	}
	merged, err = store.PostByTopic("inherit:all")
	if err != nil {
		t.Fatal(err)
	}
	if merged.Answers[inheritAskID].Status != contract.AnswerSettled || merged.Answers[inheritAskID].Value != "bring" {
		t.Fatalf("ask = %+v", merged.Answers[inheritAskID])
	}
	var said string
	for _, thread := range merged.Comments.Threads {
		for _, comment := range thread.Comments {
			said = comment.Text
		}
	}
	if said != "Done: 2 connectors, 2 skills, your instructions." {
		t.Fatalf("comment = %q", said)
	}
	if !strings.Contains(hidden.body, "Use context7 for docs.") || strings.Contains(hidden.body, home) || !strings.HasPrefix(hidden.body, "<!--") {
		t.Fatalf("hidden = %q", hidden.body)
	}
	var borrowed borrowedFile
	raw, err := os.ReadFile(filepath.Join(data, "borrowed.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &borrowed); err != nil {
		t.Fatal(err)
	}
	if len(borrowed.MCP) != 2 {
		t.Fatalf("mcp = %+v", borrowed.MCP)
	}
	for _, rec := range borrowed.MCP {
		if rec.Origin != "" || rec.Path != "" {
			t.Fatalf("mcp = %+v", borrowed.MCP)
		}
	}
	if len(borrowed.Skills) != 2 || borrowed.Skills[0].Origin != "" || borrowed.Skills[0].Path == "" {
		t.Fatalf("skills = %+v", borrowed.Skills)
	}
	if len(borrowed.Rules) != 1 || borrowed.Rules[0].Origin != "" || borrowed.Rules[0].Path == "" {
		t.Fatalf("rules = %+v", borrowed.Rules)
	}
	connectors, err := offer.Scanner.Connectors(ctx)
	if err != nil || len(connectors) != 2 || strings.Contains(connectors[0].Summary, "secret") {
		t.Fatalf("connectors = %+v %v", connectors, err)
	}

	writeFile(t, filepath.Join(home, ".claude.json"), `{
		"mcpServers": {
			"context7": {"command": "npx", "args": ["-y", "context7"]},
			"playwright": {"command": "npx", "args": ["-y", "playwright-mcp"]}
		}
	}`)
	if err := offer.Publish(ctx); err != nil {
		t.Fatal(err)
	}
	merged, err = store.PostByTopic("inherit:all")
	if err != nil {
		t.Fatal(err)
	}
	text = mustText(t, merged.Document)
	if strings.Contains(text, "context7") || strings.Contains(text, "deepwiki") || !strings.Contains(text, "playwright") {
		t.Fatalf("reopened offer = %s", text)
	}
	if _, answered := merged.Answers[inheritAskID]; answered {
		t.Fatalf("old answer stuck: %+v", merged.Answers[inheritAskID])
	}
	posts, _ = store.List(contract.Post)
	if len(posts) != 2 {
		t.Fatalf("duplicated posts: %+v", posts)
	}
	if err := offer.Answer(ctx, "all", "later"); err != nil {
		t.Fatal(err)
	}
	stateRaw, err := os.ReadFile(filepath.Join(data, "inherit.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(stateRaw), "playwright") {
		t.Fatalf("declined missing: %s", stateRaw)
	}
	if err := offer.Publish(ctx); err != nil {
		t.Fatal(err)
	}
	posts, err = store.List(contract.Post)
	if err != nil || len(posts) != 2 {
		t.Fatalf("posts after later = %+v %v", posts, err)
	}
	if err := offer.Scanner.RemoveConnector(ctx, connectors[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := offer.Scanner.RemoveConnector(ctx, connectors[1].ID); err != nil {
		t.Fatal(err)
	}
	left, err := offer.Scanner.Connectors(ctx)
	if err != nil || len(left) != 0 {
		t.Fatalf("after remove = %+v %v", left, err)
	}
	if err := offer.Scanner.RemoveConnector(ctx, connectors[0].ID); err == nil {
		t.Fatal("removed a missing connector")
	}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func mustText(t *testing.T, doc contract.Document) string {
	t.Helper()
	body, err := contract.Serialize(doc)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}
