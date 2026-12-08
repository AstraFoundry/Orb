// Package borrow reads other agents' MCP servers, skills, and rules and
// registers the ones the user picks into Orb's own config. Secret values
// move into the keychain; borrowed.json keeps names and redacted commands.
package borrow

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/orbd/infrastructure/datapath"
)

// SecretWriter stores a secret Orb owns. *keychain.Store implements it.
type SecretWriter interface {
	Write(ctx context.Context, account, secret string) error
}

// Scanner reads one home directory (a user's ~, or a fixture).
type Scanner struct {
	// Home is the directory that contains .claude, .codex, and the rest.
	// Empty uses the current user's home.
	Home string
	// DataDir is where borrowed.json is written. Empty uses datapath.Dir.
	DataDir string
	// Keys receives secret values during Borrow. Scan never calls it.
	Keys SecretWriter
	// Icons, when set, fills each connector's icons while listing them.
	// Nil skips the MCP handshake; tests leave it nil.
	Icons IconSource

	mu sync.Mutex
}

type mcpRecord struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Transport string   `json:"transport"`
	Command   string   `json:"command,omitempty"`
	Args      []string `json:"args,omitempty"`
	URL       string   `json:"url,omitempty"`
	Env       []string `json:"env,omitempty"`
	Headers   []string `json:"headers,omitempty"`
	Enabled   bool     `json:"enabled"`
	Origin    string   `json:"origin"`
	Path      string   `json:"path"`
}

type mountRecord struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Path   string `json:"path"`
	Origin string `json:"origin"`
}

type borrowedFile struct {
	MCP    []mcpRecord   `json:"mcp"`
	Skills []mountRecord `json:"skills"`
	Rules  []mountRecord `json:"rules"`
}

type foundItem struct {
	item    domain.Borrowable
	mcp     *mcpRecord
	secrets []kept
}

// Scan lists configuration Orb can register. Summaries never contain secret
// values. IDs are stable for the same file, kind, origin, and name.
func (s *Scanner) Scan(ctx context.Context) ([]domain.Borrowable, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	found, err := s.collect(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Borrowable, len(found))
	for i := range found {
		out[i] = found[i].item
	}
	return out, nil
}

// Borrow registers items into <data>/borrowed.json. MCP env and header values,
// and secret-looking arguments, are written to the keychain under
// si.astrafoundry.orb. The JSON file keeps key names and redacted args.
// Skills and rules are referenced by path and are not copied.
func (s *Scanner) Borrow(ctx context.Context, items []domain.Borrowable) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	found, err := s.collect(ctx)
	if err != nil {
		return err
	}
	byID := make(map[string]foundItem, len(found))
	for _, f := range found {
		byID[f.item.ID] = f
	}
	chosen := make([]foundItem, 0, len(items))
	for _, it := range items {
		f, ok := byID[it.ID]
		if !ok {
			return fmt.Errorf("borrow: %s is not in the current scan", it.ID)
		}
		chosen = append(chosen, f)
	}
	return s.writeChosen(ctx, chosen)
}

func (s *Scanner) writeChosen(ctx context.Context, chosen []foundItem) error {
	for _, f := range chosen {
		for _, sec := range f.secrets {
			if s.Keys == nil {
				return fmt.Errorf("borrow: no keychain is configured")
			}
			if err := s.Keys.Write(ctx, sec.account, sec.value); err != nil {
				return fmt.Errorf("borrow: keychain: %w", err)
			}
		}
	}
	return s.merge(chosen)
}

func (s *Scanner) collect(ctx context.Context) ([]foundItem, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	home, err := s.home()
	if err != nil {
		return nil, err
	}
	var found []foundItem
	steps := []func(string, *[]foundItem) error{
		s.scanClaude,
		s.scanCodex,
		s.scanCursor,
		s.scanGemini,
		s.scanAntigravity,
		s.scanOpenCode,
		s.scanKimi,
		s.scanQwen,
		s.scanAgentsSkills,
	}
	for _, step := range steps {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := step(home, &found); err != nil {
			return nil, err
		}
	}
	disambiguate(found)
	borrowed, err := s.borrowedIDs()
	if err != nil {
		return nil, err
	}
	for i := range found {
		if borrowed[found[i].item.ID] {
			found[i].item.Borrowed = true
		}
	}
	sort.Slice(found, func(i, j int) bool { return found[i].item.ID < found[j].item.ID })
	assignConflicts(found)
	return found, nil
}

func disambiguate(found []foundItem) {
	counts := map[string]int{}
	for i := range found {
		counts[found[i].item.ID]++
	}
	for i := range found {
		if counts[found[i].item.ID] < 2 {
			continue
		}
		found[i].setID(found[i].item.ID + "#" + shortHash(found[i].item.Path+"\x00"+found[i].item.Name))
	}
}

func assignConflicts(found []foundItem) {
	groups := map[string][]int{}
	var order []string
	for i := range found {
		key := string(found[i].item.Kind) + "\x00" + found[i].item.Name
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], i)
	}
	for _, key := range order {
		idxs := groups[key]
		if len(idxs) < 2 {
			continue
		}
		primary := found[idxs[0]].item.ID
		for _, i := range idxs[1:] {
			found[i].item.Conflict = primary
		}
	}
}

func (f *foundItem) setID(id string) {
	f.item.ID = id
	if f.mcp != nil {
		f.mcp.ID = id
	}
}

func (s *Scanner) scanClaude(home string, dst *[]foundItem) error {
	path := filepath.Join(home, ".claude.json")
	b, err := readLimited(path, 2<<20)
	if os.IsNotExist(err) {
		// still scan skills and rules
	} else if err != nil {
		return err
	} else {
		var doc struct {
			MCPServers map[string]json.RawMessage `json:"mcpServers"`
			Projects   map[string]struct {
				MCPServers map[string]json.RawMessage `json:"mcpServers"`
			} `json:"projects"`
		}
		if err := unmarshalJSONC(b, &doc); err != nil {
			return fmt.Errorf("borrow: %s: %w", path, err)
		}
		if err := addJSONServers(dst, "claude", path, "", doc.MCPServers); err != nil {
			return err
		}
		projects := make([]string, 0, len(doc.Projects))
		for p := range doc.Projects {
			projects = append(projects, p)
		}
		sort.Strings(projects)
		for _, project := range projects {
			scope := sanitizeID(filepath.Base(project))
			if err := addJSONServers(dst, "claude", path, scope, doc.Projects[project].MCPServers); err != nil {
				return err
			}
		}
	}
	if err := walkSkills(filepath.Join(home, ".claude", "skills"), "claude", dst); err != nil {
		return err
	}
	if err := addRuleFile(filepath.Join(home, ".claude", "CLAUDE.md"), "claude", dst); err != nil {
		return err
	}
	return addRuleDir(filepath.Join(home, ".claude", "rules"), "claude", dst)
}

func (s *Scanner) scanCodex(home string, dst *[]foundItem) error {
	path := filepath.Join(home, ".codex", "config.toml")
	b, err := readLimited(path, 2<<20)
	if err == nil {
		var doc map[string]any
		if err := unmarshalTOML(b, &doc); err != nil {
			return fmt.Errorf("borrow: %s: %w", path, err)
		}
		servers := asMap(doc["mcp_servers"])
		names := make([]string, 0, len(servers))
		for name := range servers {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			m := asMap(servers[name])
			if m == nil {
				continue
			}
			addMCP(dst, "codex", path, "", name, m)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := walkSkills(filepath.Join(home, ".codex", "skills"), "codex", dst); err != nil {
		return err
	}
	return addRuleFile(filepath.Join(home, ".codex", "AGENTS.md"), "codex", dst)
}

func (s *Scanner) scanCursor(home string, dst *[]foundItem) error {
	root := filepath.Join(home, ".cursor")
	if err := addMCPFile(filepath.Join(root, "mcp.json"), "cursor", dst); err != nil {
		return err
	}
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var skillRoots []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "skills") {
			skillRoots = append(skillRoots, filepath.Join(root, e.Name()))
		}
	}
	sort.Strings(skillRoots)
	for _, dir := range skillRoots {
		if err := walkSkills(dir, "cursor", dst); err != nil {
			return err
		}
	}
	return addRuleDir(filepath.Join(root, "rules"), "cursor", dst)
}

func (s *Scanner) scanGemini(home string, dst *[]foundItem) error {
	return addMCPFile(filepath.Join(home, ".gemini", "settings.json"), "gemini", dst)
}

func (s *Scanner) scanAntigravity(home string, dst *[]foundItem) error {
	if err := addMCPFile(filepath.Join(home, ".gemini", "config", "mcp_config.json"), "agy", dst); err != nil {
		return err
	}
	if err := walkSkills(filepath.Join(home, ".gemini", "config", "skills"), "agy", dst); err != nil {
		return err
	}
	return walkSkills(filepath.Join(home, ".gemini", "antigravity-cli", "builtin", "skills"), "agy", dst)
}

func (s *Scanner) scanOpenCode(home string, dst *[]foundItem) error {
	path := filepath.Join(home, ".config", "opencode", "opencode.json")
	b, err := readLimited(path, 2<<20)
	if err == nil {
		var doc struct {
			MCP map[string]json.RawMessage `json:"mcp"`
		}
		if err := unmarshalJSONC(b, &doc); err != nil {
			return fmt.Errorf("borrow: %s: %w", path, err)
		}
		if err := addJSONServers(dst, "opencode", path, "", doc.MCP); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	return addRuleFile(filepath.Join(home, ".config", "opencode", "AGENTS.md"), "opencode", dst)
}

func (s *Scanner) scanKimi(home string, dst *[]foundItem) error {
	return addMCPFile(filepath.Join(home, ".kimi-code", "mcp.json"), "kimi", dst)
}

func (s *Scanner) scanQwen(home string, dst *[]foundItem) error {
	if err := addMCPFile(filepath.Join(home, ".qwen", "settings.json"), "qwen", dst); err != nil {
		return err
	}
	return walkSkills(filepath.Join(home, ".qwen", "skills"), "qwen", dst)
}

func (s *Scanner) scanAgentsSkills(home string, dst *[]foundItem) error {
	return walkSkills(filepath.Join(home, ".agents", "skills"), "agents", dst)
}

func addMCPFile(path, origin string, dst *[]foundItem) error {
	b, err := readLimited(path, 2<<20)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var doc struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := unmarshalJSONC(b, &doc); err != nil {
		return fmt.Errorf("borrow: %s: %w", path, err)
	}
	return addJSONServers(dst, origin, path, "", doc.MCPServers)
}

func addJSONServers(dst *[]foundItem, origin, path, scope string, servers map[string]json.RawMessage) error {
	names := make([]string, 0, len(servers))
	for name := range servers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		m, err := parseServerJSON(servers[name])
		if err != nil {
			return fmt.Errorf("borrow: %s %s: %w", path, name, err)
		}
		addMCP(dst, origin, path, scope, name, m)
	}
	return nil
}

func addMCP(dst *[]foundItem, origin, path, scope, name string, m map[string]any) {
	rec, secrets := normalizeMCP(origin, path, scope, name, m)
	*dst = append(*dst, foundItem{
		item: domain.Borrowable{
			ID:      rec.ID,
			Kind:    domain.BorrowMCP,
			Name:    name,
			Origin:  domain.AgentID(origin),
			Path:    path,
			Summary: summarize(rec),
		},
		mcp:     &rec,
		secrets: secrets,
	})
}

func normalizeMCP(origin, path, scope, name string, m map[string]any) (mcpRecord, []kept) {
	command, args := commandOf(m)
	redacted, argSecrets := redactArgs(name, args)
	envKeys, envSecs := envSecrets(name, envMap(m))
	headerKeys, headerSecs := headerSecrets(name, headerMap(m))
	id := "mcp:" + origin + ":" + sanitizeID(name)
	if scope != "" {
		id += "@" + scope
	}
	rec := mcpRecord{
		ID:        id,
		Name:      name,
		Transport: transportOf(m),
		Command:   command,
		Args:      redacted,
		URL:       firstString(m, "url"),
		Env:       envKeys,
		Headers:   headerKeys,
		Enabled:   enabledOf(m),
		Origin:    origin,
		Path:      path,
	}
	return rec, append(append(argSecrets, envSecs...), headerSecs...)
}

func summarize(rec mcpRecord) string {
	var b strings.Builder
	if !rec.Enabled {
		b.WriteString("disabled; ")
	}
	b.WriteString(rec.Transport)
	b.WriteByte(' ')
	if rec.Transport == "stdio" {
		b.WriteString(rec.Command)
		for _, a := range rec.Args {
			b.WriteByte(' ')
			b.WriteString(a)
		}
	} else if rec.URL != "" {
		b.WriteString(rec.URL)
	}
	if len(rec.Env) > 0 {
		b.WriteString(" env ")
		for i, k := range rec.Env {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(k)
			b.WriteString("=<redacted>")
		}
	}
	if len(rec.Headers) > 0 {
		b.WriteString(" headers ")
		for i, k := range rec.Headers {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(k)
			b.WriteString("=<redacted>")
		}
	}
	return clip(b.String(), 200)
}

func walkSkills(root, origin string, dst *[]foundItem) error {
	info, err := os.Stat(root)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return nil
	}
	return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if name == ".git" || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if name != "SKILL.md" {
			return nil
		}
		return addSkill(path, origin, dst)
	})
}

func addSkill(skillFile, origin string, dst *[]foundItem) error {
	b, err := readLimited(skillFile, 32<<10)
	if err != nil {
		return err
	}
	fm, _ := splitFrontmatter(string(b))
	dir := filepath.Dir(skillFile)
	name := fm["name"]
	if name == "" {
		name = filepath.Base(dir)
	}
	desc := fm["description"]
	summary := desc
	if strings.Contains(filepath.ToSlash(skillFile), "/.system/") || strings.Contains(filepath.ToSlash(skillFile), "/builtin/") {
		if summary != "" {
			summary = "system: " + summary
		} else {
			summary = "system"
		}
	}
	id := "skill:" + origin + ":" + sanitizeID(name)
	*dst = append(*dst, foundItem{item: domain.Borrowable{
		ID:      id,
		Kind:    domain.BorrowSkill,
		Name:    name,
		Origin:  domain.AgentID(origin),
		Path:    skillFile,
		Summary: clip(summary, 240),
	}})
	return nil
}

func addRuleDir(dir, origin string, dst *[]foundItem) error {
	for _, pattern := range []string{"*.md", "*.mdc"} {
		matches, err := filepath.Glob(filepath.Join(dir, pattern))
		if err != nil {
			return err
		}
		sort.Strings(matches)
		for _, path := range matches {
			if err := addRuleFile(path, origin, dst); err != nil {
				return err
			}
		}
	}
	return nil
}

func addRuleFile(path, origin string, dst *[]foundItem) error {
	b, err := readLimited(path, 16<<10)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(b)) == "" {
		return nil
	}
	_, body := splitFrontmatter(string(b))
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	*dst = append(*dst, foundItem{item: domain.Borrowable{
		ID:      "rule:" + origin + ":" + sanitizeID(stem),
		Kind:    domain.BorrowRule,
		Name:    stem,
		Origin:  domain.AgentID(origin),
		Path:    path,
		Summary: clip(firstHeading(body), 200),
	}})
	return nil
}

func (s *Scanner) merge(chosen []foundItem) error {
	dir, err := s.dataDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("borrow: %w", err)
	}
	path := filepath.Join(dir, "borrowed.json")
	file, err := readBorrowed(path)
	if err != nil {
		return err
	}
	for _, f := range chosen {
		switch f.item.Kind {
		case domain.BorrowMCP:
			if f.mcp == nil {
				return fmt.Errorf("borrow: %s has no server record", f.item.ID)
			}
			file.MCP = upsertMCP(file.MCP, *f.mcp)
		case domain.BorrowSkill:
			file.Skills = upsertMount(file.Skills, mountRecord{
				ID: f.item.ID, Name: f.item.Name, Path: filepath.Dir(f.item.Path), Origin: string(f.item.Origin),
			})
		case domain.BorrowRule:
			file.Rules = upsertMount(file.Rules, mountRecord{
				ID: f.item.ID, Name: f.item.Name, Path: f.item.Path, Origin: string(f.item.Origin),
			})
		default:
			return fmt.Errorf("borrow: unknown kind %s", f.item.Kind)
		}
	}
	return writeBorrowed(path, file)
}

func writeBorrowed(path string, file borrowedFile) error {
	body, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return fmt.Errorf("borrow: %w", err)
	}
	body = append(body, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, body, 0o600); err != nil {
		return fmt.Errorf("borrow: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("borrow: %w", err)
	}
	return nil
}

func readBorrowed(path string) (borrowedFile, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return borrowedFile{}, nil
	}
	if err != nil {
		return borrowedFile{}, fmt.Errorf("borrow: %w", err)
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return borrowedFile{}, nil
	}
	var file borrowedFile
	if err := json.Unmarshal(b, &file); err != nil {
		return borrowedFile{}, fmt.Errorf("borrow: %s: %w", path, err)
	}
	return file, nil
}

func (s *Scanner) borrowedIDs() (map[string]bool, error) {
	dir, err := s.dataDir()
	if err != nil {
		return nil, err
	}
	file, err := readBorrowed(filepath.Join(dir, "borrowed.json"))
	if err != nil {
		return nil, err
	}
	set := map[string]bool{}
	for _, m := range file.MCP {
		set[m.ID] = true
	}
	for _, m := range file.Skills {
		set[m.ID] = true
	}
	for _, m := range file.Rules {
		set[m.ID] = true
	}
	return set, nil
}

func upsertMCP(list []mcpRecord, rec mcpRecord) []mcpRecord {
	for i := range list {
		if list[i].ID == rec.ID {
			list[i] = rec
			return list
		}
	}
	return append(list, rec)
}

func upsertMount(list []mountRecord, rec mountRecord) []mountRecord {
	for i := range list {
		if list[i].ID == rec.ID {
			list[i] = rec
			return list
		}
	}
	return append(list, rec)
}

func (s *Scanner) home() (string, error) {
	if s.Home != "" {
		return s.Home, nil
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("borrow: home: %w", err)
	}
	return h, nil
}

func (s *Scanner) dataDir() (string, error) {
	if s.DataDir != "" {
		return s.DataDir, nil
	}
	return datapath.Dir()
}

func sanitizeID(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			if b.Len() > 0 && b.String()[b.Len()-1] != '-' {
				b.WriteByte('-')
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "item"
	}
	if len(out) > 48 {
		out = out[:48]
	}
	return out
}

func shortHash(s string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return strconv.FormatUint(uint64(h.Sum32()), 16)
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

var _ application.Borrowing = (*Scanner)(nil)
