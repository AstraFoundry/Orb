// Package skills loads, runs, and learns Orb's skills.
// Command skills live in <data>/skills/<id>/skill.json. Procedural skills
// live in <data>/skills/<category>/<name>/SKILL.md (ADR 020). Borrowed
// SKILL.md directories are mounted from <data>/borrowed.json and are not copied.
package skills

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/skill"
	"orb.local/orbd/infrastructure/datapath"
)

const maxOutput = 8 * 1024

// Author writes a skill into dir. The composition root sets it to a mounted
// coding agent. Learn does not call the brain itself.
type Author func(ctx context.Context, instructions, dir string) error

// Service implements application.Skills.
type Service struct {
	// DataDir overrides Orb's data directory. Tests pass a temp dir.
	DataDir string
	// Author is required by Learn.
	Author Author
	// Timeout is the default command timeout. Zero means 20s.
	Timeout time.Duration
}

type definition struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Kind        string    `json:"kind"`
	Description string    `json:"description"`
	Target      string    `json:"target"`
	Status      string    `json:"status,omitempty"`
	Problem     string    `json:"problem,omitempty"`
	Commands    []command `json:"commands"`
	CreatedAt   time.Time `json:"createdAt,omitempty"`
}

type command struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Args        []string `json:"args,omitempty"`
	Template    string   `json:"template,omitempty"`
	Script      string   `json:"script,omitempty"`
	TimeoutSec  int      `json:"timeoutSec,omitempty"`
}

// Load returns skills defined on disk and borrowed SKILL.md directories.
func (s *Service) Load() ([]domain.Skill, error) {
	root, err := s.root()
	if err != nil {
		return nil, err
	}
	native, err := loadNative(filepath.Join(root, "skills"))
	if err != nil {
		return nil, err
	}
	borrowed, err := loadBorrowed(filepath.Join(root, "borrowed.json"))
	if err != nil {
		return nil, err
	}
	docs, err := loadDocuments(filepath.Join(root, "skills"))
	if err != nil {
		return nil, err
	}
	return append(append(native, borrowed...), docs...), nil
}

// Learn writes a skeleton and AUTHORING.md, calls Author, then checks the
// result. Each command's script is run with --check.
func (s *Service) Learn(ctx context.Context, target string) (domain.Skill, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return domain.Skill{}, fmt.Errorf("skills: target is empty")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	root, err := s.root()
	if err != nil {
		return domain.Skill{}, err
	}
	kind := kindFor(target)
	id := slug(target)
	dir := filepath.Join(root, "skills", id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return domain.Skill{}, fmt.Errorf("skills: %w", err)
	}
	def := definition{
		ID:        id,
		Name:      displayName(target),
		Kind:      string(kind),
		Target:    target,
		Status:    string(domain.SkillLearning),
		Commands:  []command{},
		CreatedAt: time.Now().UTC(),
	}
	if err := writeDef(filepath.Join(dir, "skill.json"), def); err != nil {
		return domain.Skill{}, err
	}
	instructions := authoringDoc(target, kind)
	if err := os.WriteFile(filepath.Join(dir, "AUTHORING.md"), []byte(instructions), 0o644); err != nil {
		return domain.Skill{}, fmt.Errorf("skills: %w", err)
	}
	if s.Author == nil {
		err := fmt.Errorf("skills: no author is configured")
		return s.fail(dir, def, err)
	}
	if err := s.Author(ctx, instructions, dir); err != nil {
		return s.fail(dir, def, err)
	}
	return s.validate(ctx, dir, target)
}

// Run executes one command. Borrowed skills return the SKILL.md body.
// CLI commands expand {arg} placeholders. Web and app commands read a JSON
// envelope from the script.
func (s *Service) Run(ctx context.Context, skill domain.Skill, command string, args map[string]string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if skill.Kind == domain.SkillBorrowed {
		return borrowedBody(skill.Path)
	}
	if skill.Path == "" {
		return "", fmt.Errorf("skills: skill has no path")
	}
	def, err := readDef(filepath.Join(skill.Path, "skill.json"))
	if err != nil {
		return "", err
	}
	cmd, err := findCommand(def, command)
	if err != nil {
		return "", err
	}
	switch skill.Kind {
	case domain.SkillCLI:
		if strings.TrimSpace(cmd.Template) == "" {
			return "", fmt.Errorf("skills: %s has no template", cmd.Name)
		}
		argv, err := expandTemplate(cmd.Template, args)
		if err != nil {
			return "", err
		}
		return runCmd(ctx, skill.Path, argv, s.timeout(cmd))
	case domain.SkillWeb, domain.SkillApp:
		return s.runScript(ctx, skill.Path, cmd, args)
	default:
		return "", fmt.Errorf("skills: unknown kind %s", skill.Kind)
	}
}

func (s *Service) validate(ctx context.Context, dir, target string) (domain.Skill, error) {
	def, err := readDef(filepath.Join(dir, "skill.json"))
	if err != nil {
		sk := domain.Skill{
			ID: domain.SkillID(filepath.Base(dir)), Target: target, Path: dir,
			Status: domain.SkillFailed, Problem: clip(err.Error(), 200),
		}
		return sk, err
	}
	if def.ID == "" {
		def.ID = filepath.Base(dir)
	}
	if def.Target == "" {
		def.Target = target
	}
	if err := checkDef(dir, &def); err != nil {
		return s.fail(dir, def, err)
	}
	for _, cmd := range def.Commands {
		if err := s.checkCommand(ctx, dir, cmd); err != nil {
			return s.fail(dir, def, err)
		}
	}
	def.Status = string(domain.SkillReady)
	def.Problem = ""
	if def.CreatedAt.IsZero() {
		def.CreatedAt = time.Now().UTC()
	}
	if err := writeDef(filepath.Join(dir, "skill.json"), def); err != nil {
		return domain.Skill{}, err
	}
	return toDomain(def, dir), nil
}

func (s *Service) fail(dir string, def definition, err error) (domain.Skill, error) {
	def.Status = string(domain.SkillFailed)
	def.Problem = clip(err.Error(), 200)
	_ = writeDef(filepath.Join(dir, "skill.json"), def)
	sk := toDomain(def, dir)
	sk.Status = domain.SkillFailed
	sk.Problem = def.Problem
	return sk, err
}

func (s *Service) checkCommand(ctx context.Context, dir string, cmd command) error {
	path, err := safeScript(dir, cmd.Script)
	if err != nil {
		return fmt.Errorf("skills: %s: %w", cmd.Name, err)
	}
	out, err := runCmd(ctx, dir, []string{interpreter(path), path, "--check"}, s.timeout(cmd))
	if err != nil {
		return fmt.Errorf("skills: %s --check: %w", cmd.Name, err)
	}
	out = strings.TrimSpace(out)
	if out == "" || !strings.HasPrefix(out, "{") {
		return nil
	}
	ok, _, msg, perr := parseEnvelope(out)
	if perr != nil {
		return nil
	}
	if !ok {
		if msg == "" {
			msg = "check failed"
		}
		return fmt.Errorf("skills: %s --check: %s", cmd.Name, msg)
	}
	return nil
}

func (s *Service) runScript(ctx context.Context, dir string, cmd command, args map[string]string) (string, error) {
	path, err := safeScript(dir, cmd.Script)
	if err != nil {
		return "", err
	}
	if args == nil {
		args = map[string]string{}
	}
	payload, err := json.Marshal(args)
	if err != nil {
		return "", fmt.Errorf("skills: %w", err)
	}
	argv := []string{interpreter(path), path, string(payload)}
	out, err := runCmd(ctx, dir, argv, s.timeout(cmd))
	if err != nil {
		return out, err
	}
	ok, data, msg, perr := parseEnvelope(out)
	if perr != nil {
		return "", perr
	}
	if !ok {
		if msg == "" {
			msg = "command failed"
		}
		return "", fmt.Errorf("skills: %s", msg)
	}
	return data, nil
}

func (s *Service) timeout(cmd command) time.Duration {
	if cmd.TimeoutSec > 0 {
		return time.Duration(cmd.TimeoutSec) * time.Second
	}
	if s != nil && s.Timeout > 0 {
		return s.Timeout
	}
	return 20 * time.Second
}

func (s *Service) root() (string, error) {
	if s.DataDir != "" {
		return s.DataDir, nil
	}
	return datapath.Dir()
}

func loadNative(dir string) ([]domain.Skill, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("skills: %w", err)
	}
	var out []domain.Skill
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		// A category holds <name>/SKILL.md and has no skill.json. A command
		// skill directory that lost its skill.json still fails the load.
		jsonPath := filepath.Join(dir, e.Name(), "skill.json")
		if _, err := os.Stat(jsonPath); err != nil {
			if os.IsNotExist(err) && categoryDir(filepath.Join(dir, e.Name())) {
				continue
			}
		}
		def, err := readDef(jsonPath)
		if err != nil {
			return nil, err
		}
		if def.ID == "" {
			def.ID = e.Name()
		}
		out = append(out, toDomain(def, filepath.Join(dir, e.Name())))
	}
	return out, nil
}

// categoryDir reports whether dir is a Hermes-style category: child
// directories that each hold a SKILL.md, and no command skill.json.
func categoryDir(dir string) bool {
	kids, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	found := false
	for _, kid := range kids {
		if !kid.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, kid.Name(), "SKILL.md")); err == nil {
			found = true
		}
	}
	return found
}

// loadDocuments reads <category>/<name>/SKILL.md skills. The seed is written
// by the first-start hook; a missing tree is an empty list.
func loadDocuments(dir string) ([]domain.Skill, error) {
	lib := skill.Library{Root: dir}
	names, err := lib.List()
	if err != nil {
		return nil, err
	}
	var out []domain.Skill
	for _, name := range names {
		text, err := lib.View(name)
		if err != nil {
			return nil, err
		}
		fm, _ := splitFront(text)
		desc := ""
		if fm != nil {
			desc = fm["description"]
		}
		path, err := lib.Dir(name)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(filepath.Join(path, "SKILL.md"))
		created := time.Time{}
		if err == nil {
			created = info.ModTime()
		}
		out = append(out, domain.Skill{
			ID:          domain.SkillID(name),
			Name:        name,
			Kind:        domain.SkillDocument,
			Description: desc,
			Status:      domain.SkillReady,
			Path:        path,
			CreatedAt:   created,
		})
	}
	return out, nil
}

type borrowedFile struct {
	Skills []struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Path   string `json:"path"`
		Origin string `json:"origin"`
	} `json:"skills"`
}

func loadBorrowed(path string) ([]domain.Skill, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("skills: %w", err)
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return nil, nil
	}
	var file borrowedFile
	if err := json.Unmarshal(b, &file); err != nil {
		return nil, fmt.Errorf("skills: borrowed.json: %w", err)
	}
	var out []domain.Skill
	for _, rec := range file.Skills {
		dir, filePath, err := skillLocation(rec.Path)
		if err != nil {
			continue
		}
		body, err := os.ReadFile(filePath)
		if err != nil {
			continue
		}
		fm, _ := splitFront(string(body))
		name := fm["name"]
		if name == "" {
			name = rec.Name
		}
		if name == "" {
			name = filepath.Base(dir)
		}
		id := rec.ID
		if id == "" {
			id = "borrowed:" + name
		}
		info, err := os.Stat(filePath)
		created := time.Time{}
		if err == nil {
			created = info.ModTime()
		}
		out = append(out, domain.Skill{
			ID:          domain.SkillID(id),
			Name:        name,
			Kind:        domain.SkillBorrowed,
			Description: fm["description"],
			Origin:      rec.Origin,
			Status:      domain.SkillReady,
			Path:        dir,
			CreatedAt:   created,
		})
	}
	return out, nil
}

func skillLocation(path string) (dir, file string, err error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", "", err
	}
	if info.IsDir() {
		return path, filepath.Join(path, "SKILL.md"), nil
	}
	if filepath.Base(path) == "SKILL.md" {
		return filepath.Dir(path), path, nil
	}
	return "", "", fmt.Errorf("skills: %s is not a skill", path)
}

func borrowedBody(path string) (string, error) {
	_, file, err := skillLocation(path)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("skills: %w", err)
	}
	if len(b) > 100_000 {
		b = b[:100_000]
	}
	_, body := splitFront(string(b))
	body = strings.TrimSpace(body)
	if body == "" {
		body = strings.TrimSpace(string(b))
	}
	return body, nil
}

func kindFor(target string) domain.SkillKind {
	low := strings.ToLower(target)
	if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") {
		return domain.SkillWeb
	}
	if strings.HasSuffix(low, ".app") || strings.Contains(low, ".app/") {
		return domain.SkillApp
	}
	return domain.SkillCLI
}

func slug(target string) string {
	base := target
	if u, err := parseURL(target); err == nil && u != "" {
		base = u
	} else {
		base = filepath.Base(target)
		base = strings.TrimSuffix(base, filepath.Ext(base))
	}
	base = strings.ToLower(base)
	var b strings.Builder
	dash := false
	for _, r := range base {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
			continue
		}
		if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		s = "skill"
	}
	if s[0] < 'a' || s[0] > 'z' {
		s = "skill-" + s
	}
	if len(s) > 48 {
		s = strings.Trim(s[:48], "-")
	}
	return s
}

func parseURL(target string) (string, error) {
	if !strings.Contains(target, "://") {
		return "", fmt.Errorf("not a url")
	}
	i := strings.Index(target, "://")
	rest := target[i+3:]
	host, _, _ := strings.Cut(rest, "/")
	host = strings.TrimSuffix(host, ".")
	if host == "" || strings.Contains(host, " ") {
		return "", fmt.Errorf("not a url")
	}
	return host, nil
}

func displayName(target string) string {
	if host, err := parseURL(target); err == nil {
		return host
	}
	base := filepath.Base(target)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

func checkDef(dir string, def *definition) error {
	if strings.TrimSpace(def.Name) == "" {
		return fmt.Errorf("skills: name is empty")
	}
	switch strings.ToLower(def.Kind) {
	case string(domain.SkillCLI):
		def.Kind = string(domain.SkillCLI)
	case string(domain.SkillWeb):
		def.Kind = string(domain.SkillWeb)
	case string(domain.SkillApp):
		def.Kind = string(domain.SkillApp)
	default:
		return fmt.Errorf("skills: kind %q is not cli, web, or app", def.Kind)
	}
	if len(def.Commands) == 0 {
		return fmt.Errorf("skills: skill has no commands")
	}
	seen := map[string]bool{}
	for i := range def.Commands {
		cmd := &def.Commands[i]
		if strings.TrimSpace(cmd.Name) == "" {
			return fmt.Errorf("skills: a command has no name")
		}
		if seen[cmd.Name] {
			return fmt.Errorf("skills: duplicate command %s", cmd.Name)
		}
		seen[cmd.Name] = true
		if _, err := safeScript(dir, cmd.Script); err != nil {
			return fmt.Errorf("skills: %s: %w", cmd.Name, err)
		}
		if def.Kind == string(domain.SkillCLI) && strings.TrimSpace(cmd.Template) == "" {
			return fmt.Errorf("skills: %s has no template", cmd.Name)
		}
	}
	return nil
}

func findCommand(def definition, name string) (command, error) {
	for _, cmd := range def.Commands {
		if cmd.Name == name {
			return cmd, nil
		}
	}
	return command{}, fmt.Errorf("skills: unknown command %s", name)
}

func toDomain(def definition, dir string) domain.Skill {
	cmds := make([]domain.SkillCommand, 0, len(def.Commands))
	for _, c := range def.Commands {
		cmds = append(cmds, domain.SkillCommand{Name: c.Name, Description: c.Description, Args: c.Args})
	}
	status := domain.SkillStatus(def.Status)
	if status == "" {
		status = domain.SkillReady
	}
	return domain.Skill{
		ID:          domain.SkillID(def.ID),
		Name:        def.Name,
		Kind:        domain.SkillKind(def.Kind),
		Description: def.Description,
		Target:      def.Target,
		Commands:    cmds,
		Status:      status,
		Problem:     def.Problem,
		Path:        dir,
		CreatedAt:   def.CreatedAt,
	}
}

func readDef(path string) (definition, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return definition{}, fmt.Errorf("skills: %w", err)
	}
	var def definition
	if err := json.Unmarshal(b, &def); err != nil {
		return definition{}, fmt.Errorf("skills: %s: %w", path, err)
	}
	return def, nil
}

func writeDef(path string, def definition) error {
	b, err := json.MarshalIndent(def, "", "  ")
	if err != nil {
		return fmt.Errorf("skills: %w", err)
	}
	b = append(b, '\n')
	if err := os.WriteFile(path, b, 0o644); err != nil {
		return fmt.Errorf("skills: %w", err)
	}
	return nil
}

func safeScript(dir, script string) (string, error) {
	if strings.TrimSpace(script) == "" {
		return "", fmt.Errorf("script is missing")
	}
	if filepath.IsAbs(script) {
		return "", fmt.Errorf("script must stay inside the skill directory")
	}
	clean := filepath.Clean(filepath.Join(dir, script))
	rel, err := filepath.Rel(dir, clean)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("script must stay inside the skill directory")
	}
	return clean, nil
}

func interpreter(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".js", ".mjs", ".cjs":
		return "node"
	default:
		return "sh"
	}
}

var placeholder = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_]*)\}`)

func expandTemplate(template string, args map[string]string) ([]string, error) {
	toks, err := tokenize(template)
	if err != nil {
		return nil, err
	}
	var missing []string
	seen := map[string]bool{}
	for i, tok := range toks {
		toks[i] = placeholder.ReplaceAllStringFunc(tok, func(m string) string {
			key := m[1 : len(m)-1]
			v, ok := args[key]
			if !ok {
				if !seen[key] {
					missing = append(missing, key)
					seen[key] = true
				}
				return m
			}
			return v
		})
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("skills: missing %s", strings.Join(missing, ", "))
	}
	return toks, nil
}

func tokenize(s string) ([]string, error) {
	var toks []string
	var b strings.Builder
	var quote byte
	flush := func() {
		if b.Len() > 0 {
			toks = append(toks, b.String())
			b.Reset()
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote {
				quote = 0
				continue
			}
			if quote == '"' && c == '\\' && i+1 < len(s) {
				i++
				b.WriteByte(s[i])
				continue
			}
			b.WriteByte(c)
			continue
		}
		switch c {
		case ' ', '\t', '\n', '\r':
			flush()
		case '\'', '"':
			quote = c
		default:
			b.WriteByte(c)
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("skills: unclosed quote in template")
	}
	flush()
	if len(toks) == 0 {
		return nil, fmt.Errorf("skills: empty command")
	}
	return toks, nil
}

func runCmd(ctx context.Context, dir string, argv []string, timeout time.Duration) (string, error) {
	if len(argv) == 0 || argv[0] == "" {
		return "", fmt.Errorf("skills: empty command")
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	var stdout capWriter
	stdout.max = maxOutput
	var stderr capWriter
	stderr.max = 1024
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	out := validPrefix(stdout.buf.Bytes())
	if err != nil {
		msg := strings.TrimSpace(validPrefix(stderr.buf.Bytes()))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		if msg != "" {
			return out, fmt.Errorf("skills: %s: %w: %s", argv[0], err, msg)
		}
		return out, fmt.Errorf("skills: %s: %w", argv[0], err)
	}
	return out, nil
}

type capWriter struct {
	buf bytes.Buffer
	max int
}

func (w *capWriter) Write(p []byte) (int, error) {
	if w.max > 0 && w.buf.Len() < w.max {
		room := w.max - w.buf.Len()
		if len(p) > room {
			_, _ = w.buf.Write(p[:room])
		} else {
			_, _ = w.buf.Write(p)
		}
	}
	return len(p), nil
}

func validPrefix(b []byte) string {
	for len(b) > 0 && !utf8.Valid(b) {
		b = b[:len(b)-1]
	}
	return string(b)
}

func parseEnvelope(out string) (ok bool, data, msg string, err error) {
	raw := extractJSON(out)
	if raw == "" {
		return false, "", "", fmt.Errorf("skills: result is not JSON")
	}
	var env struct {
		OK    bool            `json:"ok"`
		Data  json.RawMessage `json:"data"`
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		return false, "", "", fmt.Errorf("skills: result is not JSON")
	}
	if !env.OK {
		return false, "", errorText(env.Error), nil
	}
	return true, dataText(env.Data), "", nil
}

func extractJSON(out string) string {
	out = strings.TrimSpace(out)
	if strings.HasPrefix(out, "{") && json.Valid([]byte(out)) {
		return out
	}
	lines := strings.Split(out, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if strings.HasPrefix(line, "{") && json.Valid([]byte(line)) {
			return line
		}
	}
	return ""
}

func dataText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return string(raw)
}

func errorText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return "command failed"
	}
	var s string
	if json.Unmarshal(raw, &s) == nil && s != "" {
		return s
	}
	var obj struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &obj) == nil && obj.Message != "" {
		return obj.Message
	}
	return string(raw)
}

func splitFront(s string) (map[string]string, string) {
	if !strings.HasPrefix(s, "---\n") && !strings.HasPrefix(s, "---\r\n") {
		return nil, s
	}
	rest := strings.TrimPrefix(s, "---")
	rest = strings.TrimPrefix(rest, "\r\n")
	rest = strings.TrimPrefix(rest, "\n")
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return nil, s
	}
	block := rest[:end]
	body := rest[end+4:]
	body = strings.TrimPrefix(body, "\r\n")
	body = strings.TrimPrefix(body, "\n")
	out := map[string]string{}
	for _, line := range strings.Split(block, "\n") {
		k, v, ok := strings.Cut(strings.TrimRight(line, "\r"), ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k == "" {
			continue
		}
		if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
			v = v[1 : len(v)-1]
		}
		out[k] = v
	}
	return out, body
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func authoringDoc(target string, kind domain.SkillKind) string {
	return fmt.Sprintf(`# Author this Orb skill

Target: %s
Suggested kind: %s

Edit skill.json in this directory. You may change kind. A public website should be kind "cli" when a fetch is enough, and kind "web" only when the page needs the user's login. An application bundle is kind "app".

## skill.json

{
  "id": "keep-the-existing-id",
  "name": "Human name",
  "kind": "cli",
  "description": "One line",
  "target": "%s",
  "commands": [
    {
      "name": "top",
      "description": "What this command returns",
      "args": ["limit"],
      "template": "node top.js {limit}",
      "script": "top.js"
    }
  ]
}

Every command needs "script", a file in this directory (Node .js or shell .sh). CLI commands also need "template": a command line whose {arg} placeholders are filled from the call. Example: "node top.js {limit}".

## --check

Orb runs "<interpreter> <script> --check" after you finish. It must exit 0. Printing {"ok":true} is enough. Do not require the network for --check.

## Run

CLI: Orb runs the template, with a timeout (default 20s), and keeps at most 8 KB of output. The output is plain text.
Web and app: Orb runs the script with one JSON argument, the args object, and reads a single JSON envelope from stdout:

{"ok":true,"data":"text or object"}
{"ok":false,"error":"what went wrong"}

error may be a string or {"message":"..."}.

## Websites

If the page is public, fetch it with Node's fetch (or https) and set kind to "cli". Do not store cookies.
If the page needs the user to be signed in, use Chrome's DevTools port. Probe http://127.0.0.1:9222/json/version (and a few nearby ports). Drive that browser with CDP over WebSocket, using Node's built-in fetch and WebSocket or the ws package. Do not launch a second Chrome profile and do not copy cookies.

## Electron apps

Pick a free TCP port. Launch the app with --remote-debugging-port=<port> (open -a "Name" --args --remote-debugging-port=<port>, or the binary inside the .app). Connect with a tiny Node script that uses only Node built-ins or ws. Set kind to "app".

Do not put secrets in these files. Stay inside this directory.
`, target, kind, target)
}

var _ application.Skills = (*Service)(nil)
