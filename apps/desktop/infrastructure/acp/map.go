package acp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/coder/acp-go-sdk"
	"orb.local/core/domain"
)

const excerptLimit = 4 << 10

func clientCaps() acp.ClientCapabilities {
	return acp.ClientCapabilities{
		Auth:     acp.AuthCapabilities{Terminal: true},
		Fs:       acp.FileSystemCapabilities{ReadTextFile: true, WriteTextFile: true},
		Terminal: true,
		Plan:     &acp.PlanCapabilities{},
	}
}

func initRequest() acp.InitializeRequest {
	return acp.InitializeRequest{
		ProtocolVersion:    acp.ProtocolVersionNumber,
		ClientInfo:         &acp.Implementation{Name: "orb", Version: "0.0.1"},
		ClientCapabilities: clientCaps(),
	}
}

func absDir(cwd string) (string, error) {
	if strings.TrimSpace(cwd) == "" {
		return "", &problemErr{text: "A session needs a directory."}
	}
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return "", err
	}
	st, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !st.IsDir() {
		return "", &problemErr{text: abs + " is not a directory."}
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real, nil
	}
	return abs, nil
}

// inside reports the cleaned path when it stays under cwd.
func inside(cwd, path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", &problemErr{text: "Path must be absolute."}
	}
	root, err := filepath.Abs(cwd)
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	full, err := resolveUnder(path)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", &problemErr{text: "Path is outside the session directory."}
	}
	return full, nil
}

func resolveUnder(path string) (string, error) {
	path = filepath.Clean(path)
	existing := path
	var rest []string
	for {
		if _, err := os.Lstat(existing); err == nil {
			break
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			return "", &problemErr{text: "Path is outside the session directory."}
		}
		rest = append([]string{filepath.Base(existing)}, rest...)
		existing = parent
	}
	resolved, err := filepath.EvalSymlinks(existing)
	if err != nil {
		return "", err
	}
	return filepath.Join(append([]string{resolved}, rest...)...), nil
}

type chunkState struct {
	id   string
	seen bool
	text string
}

func (c *chunkState) add(id *acp.MessageId, piece string) string {
	if id != nil {
		next := string(*id)
		if c.seen && next != c.id {
			c.text = ""
		}
		c.id = next
		c.seen = true
	}
	c.text += piece
	return c.text
}

func blockText(b acp.ContentBlock) string {
	if b.Text != nil {
		return b.Text.Text
	}
	if b.Resource != nil && b.Resource.Resource.TextResourceContents != nil {
		return b.Resource.Resource.TextResourceContents.Text
	}
	if b.ResourceLink != nil {
		if b.ResourceLink.Title != nil && *b.ResourceLink.Title != "" {
			return *b.ResourceLink.Title
		}
		return b.ResourceLink.Name
	}
	return ""
}

func toolBody(content []acp.ToolCallContent) (string, []domain.FileDiff) {
	var b strings.Builder
	var diffs []domain.FileDiff
	for _, item := range content {
		switch {
		case item.Content != nil:
			if text := blockText(item.Content.Content); text != "" {
				if b.Len() > 0 {
					b.WriteByte('\n')
				}
				b.WriteString(text)
			}
		case item.Diff != nil:
			old := ""
			if item.Diff.OldText != nil {
				old = *item.Diff.OldText
			}
			diffs = append(diffs, domain.FileDiff{
				Path:    item.Diff.Path,
				OldText: clipBytes(old, excerptLimit),
				NewText: clipBytes(item.Diff.NewText, excerptLimit),
			})
		case item.Terminal != nil:
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString("[terminal " + string(item.Terminal.TerminalId) + "]")
		}
	}
	return clipBytes(b.String(), excerptLimit), diffs
}

func clipBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

func locPaths(locs []acp.ToolCallLocation) []string {
	out := make([]string, 0, len(locs))
	for _, l := range locs {
		if l.Path != "" {
			out = append(out, l.Path)
		}
	}
	return out
}

func cloneTool(t domain.ToolCall) domain.ToolCall {
	if t.Locations != nil {
		t.Locations = append([]string(nil), t.Locations...)
	}
	if t.Diffs != nil {
		t.Diffs = append([]domain.FileDiff(nil), t.Diffs...)
	}
	return t
}

func modesAndModels(modes *acp.SessionModeState, opts []acp.SessionConfigOption) (modeIDs, modelIDs []string) {
	seenMode := map[string]struct{}{}
	addMode := func(id string) {
		if id == "" {
			return
		}
		if _, ok := seenMode[id]; ok {
			return
		}
		seenMode[id] = struct{}{}
		modeIDs = append(modeIDs, id)
	}
	if modes != nil {
		for _, m := range modes.AvailableModes {
			addMode(string(m.Id))
		}
	}
	for _, opt := range opts {
		sel := opt.Select
		if sel == nil {
			continue
		}
		cat := ""
		if sel.Category != nil {
			cat = string(*sel.Category)
		}
		id := string(sel.Id)
		values := selectValues(sel.Options)
		switch {
		case cat == string(acp.SessionConfigOptionCategoryMode) || (cat == "" && id == "mode"):
			if sel.CurrentValue != "" {
				addMode(string(sel.CurrentValue))
			}
			for _, v := range values {
				addMode(v)
			}
		case cat == string(acp.SessionConfigOptionCategoryModel) || (cat == "" && id == "model"):
			modelIDs = append(modelIDs, currentFirst(string(sel.CurrentValue), values)...)
		}
	}
	return modeIDs, modelIDs
}

func selectValues(opts acp.SessionConfigSelectOptions) []string {
	var out []string
	if opts.Ungrouped != nil {
		for _, o := range *opts.Ungrouped {
			out = append(out, string(o.Value))
		}
	}
	if opts.Grouped != nil {
		for _, g := range *opts.Grouped {
			for _, o := range g.Options {
				out = append(out, string(o.Value))
			}
		}
	}
	return out
}

func currentFirst(cur string, vals []string) []string {
	out := make([]string, 0, len(vals)+1)
	seen := map[string]struct{}{}
	add := func(v string) {
		if v == "" {
			return
		}
		if _, ok := seen[v]; ok {
			return
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	add(cur)
	for _, v := range vals {
		add(v)
	}
	return out
}

func detailFromRaw(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		if s := strings.Trim(string(raw), `"`); s != "" && !strings.HasPrefix(s, "{") {
			return clip(s, 240)
		}
		return ""
	}
	if cmd, ok := m["command"].(string); ok && cmd != "" {
		parts := []string{cmd}
		if args, ok := m["args"].([]any); ok {
			for _, a := range args {
				parts = append(parts, stringify(a))
			}
		}
		return strings.Join(parts, " ")
	}
	for _, key := range []string{"path", "file_path", "filePath", "url"} {
		if s, ok := m[key].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

func stringify(v any) string {
	switch t := v.(type) {
	case string:
		return t
	default:
		b, err := json.Marshal(t)
		if err != nil {
			return ""
		}
		return string(b)
	}
}

func permissionOptions(opts []acp.PermissionOption) []domain.PermissionOption {
	out := make([]domain.PermissionOption, len(opts))
	for i, o := range opts {
		out[i] = domain.PermissionOption{
			ID:   string(o.OptionId),
			Name: o.Name,
			Kind: domain.PermissionOptionKind(o.Kind),
		}
	}
	return out
}

func optionKind(opts []domain.PermissionOption, id string) (domain.PermissionOptionKind, bool) {
	for _, o := range opts {
		if o.ID == id {
			return o.Kind, true
		}
	}
	return "", false
}

func loginLine(id domain.AgentID, methods []acp.AuthMethod) string {
	argv := catalogArgv(id)
	if len(argv) == 0 {
		return ""
	}
	for _, m := range methods {
		if m.Terminal == nil {
			continue
		}
		args := append([]string{}, m.Terminal.Args...)
		if len(args) == 0 && id == "kimi" {
			args = []string{"--login"}
		}
		return strings.Join(append(argv, args...), " ")
	}
	if id == "kimi" {
		return strings.Join(append(argv, "--login"), " ")
	}
	return ""
}

func needsAuthProblem(agent domain.Agent, methods []acp.AuthMethod) string {
	name := agent.Name
	if name == "" {
		name = string(agent.ID)
	}
	if agent.ID == "kimi" {
		if cmd := loginLine(agent.ID, methods); cmd != "" {
			return "Sign in to Kimi first: " + cmd
		}
		return "Sign in to Kimi first"
	}
	return "Sign in to " + name + " first."
}

func stoppedProblem(stderr string) string {
	if line := firstLine(stderr); line != "" && !strings.Contains(strings.ToLower(line), "panic") {
		return line
	}
	return "The agent stopped before it answered."
}

func planSteps(entries []acp.PlanEntry) []domain.PlanStep {
	steps := make([]domain.PlanStep, len(entries))
	for i, e := range entries {
		steps[i] = domain.PlanStep{Text: e.Content, Status: domain.PlanStepStatus(e.Status)}
	}
	return steps
}
