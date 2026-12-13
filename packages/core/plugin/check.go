package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"path"
	"sort"
	"strings"

	"orb.local/core/domain"
	"orb.local/core/jsonschema"
	"orb.local/core/orbstyle"
	"orb.local/core/skill"
	"orb.local/core/surface"
)

// Installed is a plugin that is already on this Mac.
type Installed struct {
	ID      domain.PluginID
	Version string
}

// Env is what Check knows about this Orb besides the folder it is reading.
type Env struct {
	OrbVersion string
	Installed  []Installed
	BuiltIns   []BuiltIn
	Live       []Live
	Language   string
	// PreviousPrompts is the live text of this plugin's prompt files, keyed
	// by path. Check uses it for the bullet-id rules. Nil skips them.
	PreviousPrompts map[string]string
	// OrbWritten applies the keep-half rule to those fragments.
	OrbWritten bool
}

// Report is the result of checking one plugin folder.
type Report struct {
	Manifest    Manifest
	Problems    []domain.PluginProblem
	Contributes []domain.PluginContribution
	Permissions []domain.PluginPermission
	Settings    *domain.PluginSettings
}

// Check parses the manifest and every file it names. Problems are all of
// them, not the first. Paths must stay inside the folder: no .., no
// absolute path, and no symlink that leaves it.
func Check(fsys fs.FS, env Env) Report {
	var report Report
	if env.BuiltIns == nil {
		env.BuiltIns = BuiltIns()
	}
	data, err := readInside(fsys, manifestFile)
	if err != nil {
		message, hint := asProblem(manifestFile, err)
		if errors.Is(err, fs.ErrNotExist) {
			message = "The folder has no orb-plugin.json."
			hint = "Add a manifest with spec set to 1."
		}
		report.Problems = []domain.PluginProblem{problem(manifestFile, 0, message, hint)}
		return report
	}
	manifest, problems := Parse(data)
	report.Manifest = manifest
	report.Problems = append(report.Problems, problems...)
	if !json.Valid(data) || (manifest.Spec == 0 && manifest.ID == "" && manifest.Name == "") {
		return report
	}
	report.Problems = append(report.Problems, checkEngines(manifest, env)...)
	report.Problems = append(report.Problems, checkRequires(manifest, env)...)
	report.Problems = append(report.Problems, checkIcon(fsys, manifest)...)
	report.Problems = append(report.Problems, checkSettingsBlock(manifest, &report)...)
	report.Problems = append(report.Problems, checkSkills(fsys, manifest)...)
	report.Problems = append(report.Problems, checkConnectors(fsys, manifest)...)
	report.Problems = append(report.Problems, checkPromptFiles(fsys, manifest, env)...)
	report.Problems = append(report.Problems, checkHooks(fsys, manifest)...)
	report.Problems = append(report.Problems, checkAgentFiles(fsys, manifest)...)
	report.Problems = append(report.Problems, checkViews(fsys, manifest)...)
	report.Problems = append(report.Problems, checkEntries(fsys, manifest)...)
	report.Problems = append(report.Problems, checkToolSchemas(manifest)...)
	report.Problems = append(report.Problems, checkBlockSchemas(manifest)...)
	report.Problems = append(report.Problems, checkThemes(manifest)...)
	report.Problems = append(report.Problems, checkEvalFiles(fsys, manifest)...)
	declared, _ := declaredPermissions(manifest.Permissions)
	report.Permissions = declared
	for _, missing := range Missing(declared, Required(manifest)) {
		report.Problems = append(report.Problems, problem(manifestFile, 0,
			"This plugin needs the "+FormatPermission(missing)+" permission.",
			"Add it to permissions. Turning the plugin on asks for it."))
	}
	_, _, conflicts := Resolve(env.BuiltIns, resolveOrder(env, manifest))
	for _, conflict := range conflicts {
		if conflict.Later != domain.PluginID(manifest.ID) && conflict.Later != "" {
			continue
		}
		report.Problems = append(report.Problems, problem(manifestFile, 0, conflict.Message, conflict.Hint))
	}
	table, localeProblems := loadLocale(fsys, env.Language)
	report.Problems = append(report.Problems, localeProblems...)
	report.Contributes = contributions(fsys, manifest, table)
	return report
}

func checkEngines(m Manifest, env Env) []domain.PluginProblem {
	if m.Engines.Orb == "" || env.OrbVersion == "" {
		return nil
	}
	ok, err := versionSatisfies(env.OrbVersion, m.Engines.Orb)
	if err != nil {
		return []domain.PluginProblem{problem(manifestFile, 0, "This Orb's version is not a semantic version.", "Set Env.OrbVersion to major.minor.patch.")}
	}
	if !ok {
		return []domain.PluginProblem{problem(manifestFile, 0,
			"This plugin needs Orb "+m.Engines.Orb+". This Orb is "+env.OrbVersion+".",
			"Upgrade Orb, or widen engines.orb.")}
	}
	return nil
}

func checkRequires(m Manifest, env Env) []domain.PluginProblem {
	var problems []domain.PluginProblem
	for _, req := range m.Requires {
		id, rang, err := splitRequire(req)
		if err != nil {
			continue
		}
		version, ok := findInstalled(env, id)
		if !ok {
			problems = append(problems, problem(manifestFile, 0, id+" is not installed, so this plugin stays off.", "Install it, or remove it from requires."))
			continue
		}
		if rang == "" || version == "" {
			continue
		}
		match, err := versionSatisfies(version, rang)
		if err != nil || !match {
			problems = append(problems, problem(manifestFile, 0, id+" "+version+" does not satisfy "+rang+".", "Install a version in that range."))
		}
	}
	return problems
}

func findInstalled(env Env, id string) (string, bool) {
	for _, item := range env.Installed {
		if string(item.ID) == id {
			return item.Version, true
		}
	}
	for _, item := range env.BuiltIns {
		if string(item.ID) == id {
			return "", true
		}
	}
	return "", false
}

func checkIcon(fsys fs.FS, m Manifest) []domain.PluginProblem {
	icon := strings.TrimSpace(m.Icon)
	if icon == "" {
		return nil
	}
	if !iconIsFile(icon) {
		if !contribPattern.MatchString(icon) {
			return []domain.PluginProblem{problem(manifestFile, 0, "Name an icon in lowercase with dashes, or give a PNG or SVG file.", "Lucide names look like timer or git-branch.")}
		}
		return nil
	}
	data, err := readLimited(fsys, icon, maxIconBytes)
	if err != nil {
		message, hint := asProblem(icon, err)
		return []domain.PluginProblem{problem(icon, 0, message, hint)}
	}
	return checkIconBytes(icon, data)
}

func checkSettingsBlock(m Manifest, report *Report) []domain.PluginProblem {
	problems := CheckSettings(m.Settings)
	if len(problems) > 0 || len(bytes.TrimSpace(m.Settings)) == 0 {
		return problems
	}
	values, more := Values(m.Settings, nil)
	report.Settings = &domain.PluginSettings{Schema: m.Settings, Values: values}
	return more
}

func checkSkills(fsys fs.FS, m Manifest) []domain.PluginProblem {
	var problems []domain.PluginProblem
	for _, item := range m.Contributes.Skills {
		if strings.TrimSpace(item.Path) == "" {
			continue
		}
		rel, err := cleanRel(item.Path)
		if err != nil {
			message, hint := asProblem(item.Path, err)
			problems = append(problems, problem(item.Path, 0, message, hint))
			continue
		}
		file := "SKILL.md"
		name := rel
		if rel != "." {
			file = path.Join(rel, "SKILL.md")
			name = path.Base(rel)
		}
		data, err := readInside(fsys, file)
		if err != nil {
			message, hint := asProblem(file, err)
			problems = append(problems, problem(file, 0, message, hint))
			continue
		}
		text := strings.ReplaceAll(string(data), "\r\n", "\n")
		if rel == "." {
			if found := frontmatterName(text); found != "" {
				name = found
			}
		}
		if err := skill.CheckDocument(name, text); err != nil {
			problems = append(problems, skillProblem(file, err))
		}
	}
	return problems
}

func skillProblem(file string, err error) domain.PluginProblem {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "frontmatter name"):
		return problem(file, 0, "The skill name must match the folder.", "Set the frontmatter name to the folder name.")
	case strings.Contains(msg, "wider than the index"):
		return problem(file, 0, "Keep the skill description to 60 characters.", "The index shows it on every turn.")
	case strings.Contains(msg, "description is empty"):
		return problem(file, 0, "Give the skill a description.", "One sentence, at most 60 characters.")
	case strings.Contains(msg, "description is too long"):
		return problem(file, 0, "Keep the skill description to 60 characters.", "The index shows it on every turn.")
	case strings.Contains(msg, "body is empty"):
		return problem(file, 0, "Give the skill a body.", "Write the steps under the frontmatter.")
	case strings.Contains(msg, "body is too long"):
		return problem(file, 0, "Keep the skill body to 100000 characters.", "Move the rest into a reference file.")
	case strings.Contains(msg, "frontmatter"):
		return problem(file, 0, "Start SKILL.md with frontmatter.", "The first lines are ---, then name and description, then ---.")
	default:
		return problem(file, 0, "This skill does not match Orb's skill rules.", strings.TrimPrefix(msg, "skill: "))
	}
}

func frontmatterName(text string) string {
	if !strings.HasPrefix(text, "---\n") {
		return ""
	}
	rest := strings.TrimPrefix(text, "---\n")
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return ""
	}
	for _, line := range strings.Split(rest[:end], "\n") {
		key, value, ok := strings.Cut(strings.TrimRight(line, "\r"), ":")
		if !ok || strings.TrimSpace(key) != "name" {
			continue
		}
		value = strings.TrimSpace(value)
		return strings.Trim(value, `"`)
	}
	return ""
}

func checkConnectors(fsys fs.FS, m Manifest) []domain.PluginProblem {
	var problems []domain.PluginProblem
	for _, connector := range m.Contributes.Connectors {
		if connector.Command != "" {
			info, err := statInside(fsys, connector.Command)
			if err != nil {
				message, hint := asProblem(connector.Command, err)
				problems = append(problems, problem(connector.Command, 0, message, hint))
			} else if info.IsDir() {
				problems = append(problems, problem(connector.Command, 0, "The connector command is a directory.", "Point command at a program inside the plugin folder."))
			}
		}
		if connector.URL != "" {
			if message, hint := connectorURL(connector.URL); message != "" {
				problems = append(problems, problem(manifestFile, 0, message, hint))
			}
		}
	}
	return problems
}

func connectorURL(raw string) (string, string) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil {
		return "Use an https URL, or http on this machine.", "Give a host, and no user name or password in the URL."
	}
	host := parsed.Hostname()
	switch parsed.Scheme {
	case "https":
		return "", ""
	case "http":
		if host == "localhost" || host == "127.0.0.1" || host == "::1" {
			return "", ""
		}
		return "A remote connector uses https, or http on this machine.", "localhost and 127.0.0.1 are the loopback hosts."
	default:
		return "Use an https URL, or http on this machine.", "http and https are the schemes a connector may use."
	}
}

func checkPromptFiles(fsys fs.FS, m Manifest, env Env) []domain.PluginProblem {
	var problems []domain.PluginProblem
	bySlot := map[string][]Fragment{}
	for _, item := range m.Contributes.Prompts {
		if strings.TrimSpace(item.File) == "" {
			continue
		}
		data, err := readInside(fsys, item.File)
		if err != nil {
			message, hint := asProblem(item.File, err)
			problems = append(problems, problem(item.File, 0, message, hint))
			continue
		}
		text := string(data)
		if prev := env.PreviousPrompts[item.File]; strings.TrimSpace(prev) != "" {
			problems = append(problems, CheckFragment(item.File, prev, text, env.OrbWritten)...)
		}
		bySlot[item.Slot] = append(bySlot[item.Slot], Fragment{
			Plugin: domain.PluginID(m.ID), Name: m.Name, Slot: item.Slot,
			Text: text, Replace: item.Mode == "replace",
		})
	}
	for slot, own := range bySlot {
		live, more := liveFragments(env, m.ID, slot)
		problems = append(problems, more...)
		_, composeProblems := Compose(slot, append(live, own...))
		for _, item := range composeProblems {
			if item.File == "" {
				item.File = own[0].Name
			}
			problems = append(problems, item)
		}
	}
	return problems
}

func liveFragments(env Env, self, slot string) ([]Fragment, []domain.PluginProblem) {
	var out []Fragment
	var problems []domain.PluginProblem
	for _, live := range env.Live {
		if string(live.ID) == self {
			continue
		}
		needs := 0
		for _, item := range live.Manifest.Contributes.Prompts {
			if item.Slot == slot {
				needs++
			}
		}
		var matched []Fragment
		for _, fragment := range live.Fragments {
			if fragment.Slot == slot {
				if fragment.Name == "" {
					fragment.Name = liveName(live)
				}
				if fragment.Plugin == "" {
					fragment.Plugin = live.ID
				}
				matched = append(matched, fragment)
			}
		}
		if needs > len(matched) {
			problems = append(problems, problem("", 0, "The running plugin "+liveName(live)+" adds "+slot+", and its text was not provided.", "Pass the fragment text so the budget includes it."))
		}
		out = append(out, matched...)
	}
	return out, problems
}

func checkHooks(fsys fs.FS, m Manifest) []domain.PluginProblem {
	var problems []domain.PluginProblem
	for _, hook := range m.Contributes.Hooks {
		if strings.TrimSpace(hook.Command) == "" {
			continue
		}
		info, err := statInside(fsys, hook.Command)
		if err != nil {
			message, hint := asProblem(hook.Command, err)
			problems = append(problems, problem(hook.Command, 0, message, hint))
			continue
		}
		if info.IsDir() {
			problems = append(problems, problem(hook.Command, 0, "The hook command is a directory.", "Point command at a program inside the plugin folder."))
		}
	}
	return problems
}

func checkAgentFiles(fsys fs.FS, m Manifest) []domain.PluginProblem {
	var problems []domain.PluginProblem
	for _, agent := range m.Contributes.Agents {
		if strings.TrimSpace(agent.Instructions) == "" {
			continue
		}
		data, err := readInside(fsys, agent.Instructions)
		if err != nil {
			message, hint := asProblem(agent.Instructions, err)
			problems = append(problems, problem(agent.Instructions, 0, message, hint))
			continue
		}
		if strings.TrimSpace(string(data)) == "" {
			problems = append(problems, problem(agent.Instructions, 0, "The agent instructions are empty.", "Write what the worker should do."))
		}
	}
	return problems
}

func checkViews(fsys fs.FS, m Manifest) []domain.PluginProblem {
	var problems []domain.PluginProblem
	seen := map[string]bool{}
	check := func(file string) {
		if strings.TrimSpace(file) == "" || seen[file] {
			return
		}
		seen[file] = true
		data, err := readInside(fsys, file)
		if err != nil {
			message, hint := asProblem(file, err)
			problems = append(problems, problem(file, 0, message, hint))
			return
		}
		_, more := ParseView(file, data)
		problems = append(problems, more...)
	}
	for _, card := range m.Contributes.Cards {
		check(card.View)
	}
	for _, page := range m.Contributes.Pages {
		check(page.View)
	}
	return problems
}

func checkEntries(fsys fs.FS, m Manifest) []domain.PluginProblem {
	var problems []domain.PluginProblem
	seen := map[string]bool{}
	check := func(file string) {
		if strings.TrimSpace(file) == "" || seen[file] {
			return
		}
		seen[file] = true
		data, err := readInside(fsys, file)
		if err != nil {
			message, hint := asProblem(file, err)
			problems = append(problems, problem(file, 0, message, hint))
			return
		}
		if err := surface.ValidateDynamicAsset(data); err != nil {
			text := strings.TrimPrefix(err.Error(), surface.ErrInvalid.Error()+": ")
			problems = append(problems, problem(file, 0, text, "Keep the HTML self-contained: inline script and style, no network, no storage, no nested frame."))
		}
	}
	for _, page := range m.Contributes.Pages {
		check(page.Entry)
	}
	for _, block := range m.Contributes.Blocks {
		check(block.Entry)
	}
	return problems
}

func checkToolSchemas(m Manifest) []domain.PluginProblem {
	var problems []domain.PluginProblem
	for _, tool := range m.Contributes.Tools {
		if len(bytes.TrimSpace(tool.Parameters)) == 0 {
			continue
		}
		for _, item := range jsonschema.CheckSchema(tool.Parameters, jsonschema.Props) {
			problems = append(problems, problem(manifestFile, 0, item.Message, item.Hint))
		}
	}
	return problems
}

func checkBlockSchemas(m Manifest) []domain.PluginProblem {
	var problems []domain.PluginProblem
	for _, block := range m.Contributes.Blocks {
		if len(bytes.TrimSpace(block.Props)) == 0 {
			continue
		}
		for _, item := range jsonschema.CheckSchema(block.Props, jsonschema.Props) {
			problems = append(problems, problem(manifestFile, 0, item.Message, item.Hint))
		}
	}
	return problems
}

func checkThemes(m Manifest) []domain.PluginProblem {
	var problems []domain.PluginProblem
	for _, theme := range m.Contributes.Themes {
		if len(bytes.TrimSpace(theme.Orb)) == 0 {
			continue
		}
		dec := json.NewDecoder(bytes.NewReader(theme.Orb))
		dec.DisallowUnknownFields()
		var style orbstyle.Style
		if err := dec.Decode(&style); err != nil {
			problems = append(problems, problem(manifestFile, 0, "The Orb profile has a field it does not use.", "Use material, color, eyes, mood, liveliness, and reactivity."))
			continue
		}
		if err := style.Check(); err != nil {
			problems = append(problems, problem(manifestFile, 0, "The Orb profile has a value it does not take.", err.Error()))
		}
	}
	return problems
}

func checkEvalFiles(fsys fs.FS, m Manifest) []domain.PluginProblem {
	var problems []domain.PluginProblem
	total := 0
	seenID := map[string]string{}
	for _, item := range m.Contributes.Evals {
		if strings.TrimSpace(item.File) == "" {
			continue
		}
		data, err := readInside(fsys, item.File)
		if err != nil {
			message, hint := asProblem(item.File, err)
			problems = append(problems, problem(item.File, 0, message, hint))
			continue
		}
		cases, more := ParseEvals(item.File, data)
		problems = append(problems, more...)
		total += len(cases)
		for _, evalCase := range cases {
			if evalCase.ID == "" {
				continue
			}
			if prev, ok := seenID[evalCase.ID]; ok && prev != item.File {
				problems = append(problems, problem(item.File, 0, "Eval id "+evalCase.ID+" is already used in "+prev+".", "Give each case its own id."))
				continue
			}
			seenID[evalCase.ID] = item.File
		}
	}
	if total > MaxEvalCases {
		problems = append(problems, problem(manifestFile, 0, "Keep evals to 60 cases per plugin.", "This plugin has more than 60 across its eval files."))
	}
	return problems
}

func resolveOrder(env Env, m Manifest) []Live {
	var out []Live
	for _, live := range env.Live {
		if string(live.ID) != m.ID {
			out = append(out, live)
		}
	}
	out = append(out, Live{ID: domain.PluginID(m.ID), Name: m.Name, Manifest: m})
	return out
}

func loadLocale(fsys fs.FS, lang string) (map[string]string, []domain.PluginProblem) {
	lang = strings.TrimSpace(lang)
	if lang == "" || lang == "en" {
		return nil, nil
	}
	file := path.Join("locales", lang+".json")
	data, err := readInside(fsys, file)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		message, hint := asProblem(file, err)
		return nil, []domain.PluginProblem{problem(file, 0, message, hint)}
	}
	var table map[string]string
	if err := json.Unmarshal(data, &table); err != nil || table == nil {
		return nil, []domain.PluginProblem{problem(file, 0, "The locale file must be an object of English text to translated text.", "Use {\"Today\": \"今天\"}.")}
	}
	return table, nil
}

func contributions(fsys fs.FS, m Manifest, table map[string]string) []domain.PluginContribution {
	trn := func(s string) string {
		if v, ok := table[s]; ok && strings.TrimSpace(v) != "" {
			return v
		}
		return s
	}
	var out []domain.PluginContribution
	for _, item := range m.Contributes.Skills {
		name := path.Base(item.Path)
		out = append(out, domain.PluginContribution{Kind: domain.ContributeSkill, ID: name, Name: name, Target: item.Path})
	}
	for _, item := range m.Contributes.Connectors {
		target := item.Command
		if target == "" {
			target = item.URL
		}
		out = append(out, domain.PluginContribution{Kind: domain.ContributeConnector, ID: item.ID, Name: item.ID, Target: target})
	}
	for _, item := range m.Contributes.Prompts {
		title := item.Slot
		if slot, ok := LookupSlot(item.Slot); ok {
			title = slot.Title
		}
		out = append(out, domain.PluginContribution{Kind: domain.ContributePrompt, ID: item.Slot, Name: trn(title), Target: item.Slot})
	}
	for _, item := range m.Contributes.Patches {
		keys := make([]string, 0, len(item.Settings))
		for key := range item.Settings {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			out = append(out, domain.PluginContribution{Kind: domain.ContributePatch, ID: item.Plugin + ":" + key, Name: item.Plugin, Target: item.Plugin + " › " + key})
		}
	}
	for i, item := range m.Contributes.Hooks {
		id := item.Event
		if i > 0 {
			id = item.Event + "-" + path.Base(item.Command)
		}
		out = append(out, domain.PluginContribution{Kind: domain.ContributeHook, ID: id, Name: item.Event, Target: item.Event})
	}
	for _, item := range m.Contributes.Triggers {
		out = append(out, domain.PluginContribution{Kind: domain.ContributeTrigger, ID: item.ID, Name: item.ID, Target: item.Kind})
	}
	for _, item := range m.Contributes.Agents {
		out = append(out, domain.PluginContribution{Kind: domain.ContributeAgent, ID: item.ID, Name: trn(item.Name), Target: item.Tools})
	}
	for _, item := range m.Contributes.Context {
		out = append(out, domain.PluginContribution{Kind: domain.ContributeContext, ID: item.ID, Name: item.ID, Target: item.Tool})
	}
	for i, item := range m.Contributes.Intents {
		name := ""
		if len(item.Phrases) > 0 {
			name = item.Phrases[0]
		}
		out = append(out, domain.PluginContribution{Kind: domain.ContributeIntent, ID: "intent-" + itoa(i+1), Name: trn(name), Target: string(item.Action.Kind)})
	}
	for _, item := range m.Contributes.Cards {
		name := viewTitle(fsys, item.View)
		if name == "" {
			name = item.ID
		}
		out = append(out, domain.PluginContribution{Kind: domain.ContributeCard, ID: item.ID, Name: trn(name), Target: item.Slot})
	}
	for _, item := range m.Contributes.Pages {
		out = append(out, domain.PluginContribution{Kind: domain.ContributePage, ID: item.ID, Name: trn(item.Title), Target: "/x/" + m.ID + "/" + item.ID})
	}
	for _, item := range m.Contributes.Blocks {
		out = append(out, domain.PluginContribution{Kind: domain.ContributeBlock, ID: item.Name, Name: trn(item.Title), Target: item.Name})
	}
	for _, item := range m.Contributes.Tools {
		out = append(out, domain.PluginContribution{Kind: domain.ContributeTool, ID: item.Name, Name: item.Name, Target: strings.Join(item.Pages, ", ")})
	}
	for _, item := range m.Contributes.Themes {
		out = append(out, domain.PluginContribution{Kind: domain.ContributeTheme, ID: item.ID, Name: trn(item.Name), Target: item.Accent})
	}
	for _, item := range m.Contributes.Evals {
		out = append(out, domain.PluginContribution{Kind: domain.ContributeEval, ID: item.File, Name: item.File, Target: item.File})
	}
	return out
}

func viewTitle(fsys fs.FS, file string) string {
	if strings.TrimSpace(file) == "" {
		return ""
	}
	data, err := readInside(fsys, file)
	if err != nil {
		return ""
	}
	var dto struct {
		Title string `json:"title"`
	}
	if json.Unmarshal(data, &dto) != nil {
		return ""
	}
	return dto.Title
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [16]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
