package borrow

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"orb.local/core/domain"
)

func TestScanFixtureHome(t *testing.T) {
	dir := t.TempDir()
	s := &Scanner{Home: filepath.Join("testdata", "home"), DataDir: dir}
	first, err := s.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(first) == 0 || len(first) != len(second) {
		t.Fatalf("scans = %d and %d", len(first), len(second))
	}
	for i := range first {
		if first[i].ID != second[i].ID {
			t.Fatalf("id changed %s -> %s", first[i].ID, second[i].ID)
		}
	}
	byID := map[string]domain.Borrowable{}
	var blob strings.Builder
	for _, it := range first {
		byID[it.ID] = it
		blob.WriteString(it.ID)
		blob.WriteByte('\n')
		blob.WriteString(it.Summary)
		blob.WriteByte('\n')
		blob.WriteString(it.Path)
		blob.WriteByte('\n')
	}
	if strings.Contains(blob.String(), "super-secret") {
		t.Fatalf("scan leaked a secret:\n%s", blob.String())
	}

	must := func(id string) domain.Borrowable {
		t.Helper()
		it, ok := byID[id]
		if !ok {
			t.Fatalf("missing %s\n%v", id, keys(byID))
		}
		return it
	}
	fc := must("mcp:claude:firecrawl")
	if !strings.Contains(fc.Summary, "FIRECRAWL_API_KEY=<redacted>") || strings.Contains(fc.Summary, "super-secret") {
		t.Fatalf("summary = %s", fc.Summary)
	}
	pencil := must("mcp:claude:pencil@proj")
	if pencil.Kind != domain.BorrowMCP || !strings.Contains(pencil.Summary, "https://pencil.example/mcp") {
		t.Fatalf("pencil = %#v", pencil)
	}
	if !strings.Contains(must("mcp:codex:disabled").Summary, "disabled") {
		t.Fatal(must("mcp:codex:disabled").Summary)
	}
	if must("mcp:codex:deepwiki").Summary == "" || !strings.Contains(must("mcp:kimi:bare").Summary, "https://kimi.example/mcp") {
		t.Fatal("transport detection")
	}
	if must("mcp:kimi:trans").Summary == "" || !strings.HasPrefix(must("mcp:kimi:stdio").Summary, "stdio") {
		t.Fatal("kimi transports")
	}
	if !strings.HasPrefix(must("mcp:opencode:magic").Summary, "stdio npx") {
		t.Fatal(must("mcp:opencode:magic").Summary)
	}
	if !strings.Contains(must("mcp:qwen:jina").Summary, "https://mcp.jina.ai") {
		t.Fatal("qwen jsonc was not parsed")
	}
	if !strings.Contains(must("mcp:qwen:supabase").Summary, "<redacted>") {
		t.Fatal(must("mcp:qwen:supabase").Summary)
	}
	if !strings.HasPrefix(must("skill:codex:ship").Summary, "system:") {
		t.Fatal(must("skill:codex:ship").Summary)
	}
	if must("skill:cursor:extra").Name != "extra" {
		t.Fatal("skills* was not scanned")
	}
	if must("rule:claude:CLAUDE").Summary != "Claude instructions" {
		t.Fatal(must("rule:claude:CLAUDE").Summary)
	}
	if must("rule:cursor:context7").Summary != "Context7" {
		t.Fatal(must("rule:cursor:context7").Summary)
	}
	if must("skill:agents:shared").Summary != "A shared skill" {
		t.Fatalf("folded description = %q", must("skill:agents:shared").Summary)
	}
	claudeDemo := must("skill:claude:demo-skill")
	agentsDemo := must("skill:agents:demo-skill")
	if claudeDemo.Conflict == "" && agentsDemo.Conflict == "" {
		t.Fatal("expected a name conflict")
	}
	if claudeDemo.Conflict != "" && claudeDemo.Conflict != agentsDemo.ID {
		t.Fatalf("conflict = %s", claudeDemo.Conflict)
	}
	if agentsDemo.Conflict != "" && agentsDemo.Conflict != claudeDemo.ID {
		t.Fatalf("conflict = %s", agentsDemo.Conflict)
	}
	if _, ok := byID["mcp:agy:plaud"]; !ok {
		t.Fatal("antigravity mcp missing")
	}
	if strings.Contains(blob.String(), "oauth") && strings.Contains(blob.String(), "auth.json") {
		t.Fatal("credential files were imported")
	}
}

func TestBorrowMovesSecrets(t *testing.T) {
	dir := t.TempDir()
	keys := &memKeys{}
	s := &Scanner{Home: filepath.Join("testdata", "home"), DataDir: dir, Keys: keys}
	items, err := s.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var pick []domain.Borrowable
	for _, it := range items {
		switch it.ID {
		case "mcp:claude:firecrawl", "mcp:claude:pencil@proj", "mcp:codex:secretone", "mcp:opencode:magic", "mcp:qwen:supabase", "skill:claude:demo-skill", "rule:codex:AGENTS":
			pick = append(pick, it)
		}
	}
	if len(pick) != 7 {
		t.Fatalf("picked %d", len(pick))
	}
	if err := s.Borrow(context.Background(), pick); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(dir, "borrowed.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "super-secret") {
		t.Fatalf("borrowed.json leaked a secret:\n%s", body)
	}
	var file borrowedFile
	if err := json.Unmarshal(body, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.MCP) != 5 || len(file.Skills) != 1 || len(file.Rules) != 1 {
		t.Fatalf("file = %+v", file)
	}
	var fire mcpRecord
	for _, m := range file.MCP {
		if m.Name == "firecrawl" {
			fire = m
		}
		if m.Name == "magic" {
			joined := strings.Join(m.Args, " ")
			if !strings.Contains(joined, "<redacted>") || m.Command != "npx" {
				t.Fatalf("magic = %+v", m)
			}
		}
	}
	if len(fire.Env) != 1 || fire.Env[0] != "FIRECRAWL_API_KEY" || fire.Transport != "stdio" || fire.Command != "npx" {
		t.Fatalf("firecrawl = %+v", fire)
	}
	if keys.m["mcp/firecrawl/FIRECRAWL_API_KEY"] != "super-secret-fc" {
		t.Fatalf("keychain = %#v", keys.m)
	}
	if keys.m["mcp/secretone/API_TOKEN"] != "super-secret-codex-env" {
		t.Fatalf("env secret = %#v", keys.m)
	}
	if keys.m["mcp/secretone/arg/2"] != "super-secret-codex-arg" {
		t.Fatalf("arg secret = %#v", keys.m)
	}
	if keys.m["mcp/pencil/header/Authorization"] != "Bearer super-secret-pencil" {
		t.Fatalf("header = %#v", keys.m)
	}
	if keys.m["mcp/magic/arg/1"] != "super-secret-magic" {
		t.Fatalf("inline arg = %#v", keys.m)
	}
	if !strings.HasSuffix(file.Skills[0].Path, string(filepath.Separator)+"demo-skill") && !strings.HasSuffix(file.Skills[0].Path, "/demo-skill") {
		t.Fatalf("skill path = %s", file.Skills[0].Path)
	}
	again, err := s.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range again {
		if it.ID == "mcp:claude:firecrawl" && !it.Borrowed {
			t.Fatal("expected borrowed flag")
		}
	}
	if err := s.Borrow(context.Background(), pick[:1]); err != nil {
		t.Fatal(err)
	}
	body, _ = os.ReadFile(filepath.Join(dir, "borrowed.json"))
	if err := json.Unmarshal(body, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.MCP) != 5 {
		t.Fatalf("re-borrow dropped servers: %d", len(file.MCP))
	}
	info, err := os.Stat(filepath.Join(dir, "borrowed.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o", info.Mode().Perm())
	}
}

func TestEmptyRuleSkipped(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude", "CLAUDE.md"), []byte(" \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	items, err := (&Scanner{Home: home, DataDir: t.TempDir()}).Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("items = %#v", items)
	}
}

func TestStripJSONC(t *testing.T) {
	in := "{\n  \"a\": \"keep // this\",\n  \"b\": 1 // optional\n}\n"
	var doc map[string]any
	if err := unmarshalJSONC([]byte(in), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["a"] != "keep // this" || doc["b"] != float64(1) {
		t.Fatalf("%#v", doc)
	}
}

func TestRedactArgs(t *testing.T) {
	args, secrets := redactArgs("supabase", []string{"-y", "pkg", "--access-token", "super-secret-supabase", `API_KEY="super-secret-magic"`})
	if strings.Join(args, " ") != `-y pkg --access-token <redacted> API_KEY="<redacted>"` {
		t.Fatalf("args = %#v", args)
	}
	if len(secrets) != 2 || secrets[0].value != "super-secret-supabase" || secrets[1].value != "super-secret-magic" {
		t.Fatalf("secrets = %#v", secrets)
	}
}

type memKeys struct {
	m map[string]string
}

func (m *memKeys) Write(ctx context.Context, account, secret string) error {
	if m.m == nil {
		m.m = map[string]string{}
	}
	m.m[account] = secret
	return nil
}

func (m *memKeys) Delete(ctx context.Context, account string) error {
	delete(m.m, account)
	return nil
}

func keys(m map[string]domain.Borrowable) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
