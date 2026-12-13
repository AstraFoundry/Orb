package plugin

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"orb.local/core/domain"
)

// Manifest is orb-plugin.json (spec §3).
type Manifest struct {
	Spec        int             `json:"spec"`
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Version     string          `json:"version"`
	Description string          `json:"description"`
	Icon        string          `json:"icon,omitempty"`
	Author      string          `json:"author,omitempty"`
	Engines     Engines         `json:"engines,omitempty"`
	Requires    []string        `json:"requires,omitempty"`
	Permissions []string        `json:"permissions,omitempty"`
	Settings    json.RawMessage `json:"settings,omitempty"`
	Contributes Contributions   `json:"contributes,omitempty"`
}

// Engines names the Orb versions a plugin runs on.
type Engines struct {
	Orb string `json:"orb,omitempty"`
}

// Contributions is spec §4. Unknown keys are refused.
type Contributions struct {
	Skills     []SkillContribution     `json:"skills,omitempty"`
	Connectors []ConnectorContribution `json:"connectors,omitempty"`
	Prompts    []PromptContribution    `json:"prompts,omitempty"`
	Patches    []PatchContribution     `json:"patches,omitempty"`
	Hooks      []HookContribution      `json:"hooks,omitempty"`
	Triggers   []TriggerContribution   `json:"triggers,omitempty"`
	Agents     []AgentContribution     `json:"agents,omitempty"`
	Context    []ContextContribution   `json:"context,omitempty"`
	Intents    []IntentContribution    `json:"intents,omitempty"`
	Cards      []CardContribution      `json:"cards,omitempty"`
	Pages      []PageContribution      `json:"pages,omitempty"`
	Blocks     []BlockContribution     `json:"blocks,omitempty"`
	Tools      []ToolContribution      `json:"tools,omitempty"`
	Themes     []ThemeContribution     `json:"themes,omitempty"`
	Evals      []EvalContribution      `json:"evals,omitempty"`
}

type SkillContribution struct {
	Path string `json:"path"`
}

type ConnectorContribution struct {
	ID      string            `json:"id"`
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	URL     string            `json:"url,omitempty"`
	Secret  string            `json:"secret,omitempty"`
}

type PromptContribution struct {
	Slot string `json:"slot"`
	File string `json:"file"`
	Mode string `json:"mode,omitempty"`
}

type PatchContribution struct {
	Plugin   string                     `json:"plugin"`
	Settings map[string]json.RawMessage `json:"settings"`
}

type HookContribution struct {
	Event     string `json:"event"`
	Match     string `json:"match,omitempty"`
	Command   string `json:"command"`
	TimeoutMS *int   `json:"timeout_ms,omitempty"`
}

type TriggerContribution struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Spec   string `json:"spec,omitempty"`
	Prompt string `json:"prompt"`
}

type AgentContribution struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Instructions string `json:"instructions"`
	Tools        string `json:"tools"`
	Model        string `json:"model,omitempty"`
}

type ContextContribution struct {
	ID       string `json:"id"`
	Tool     string `json:"tool"`
	Every    string `json:"every"`
	MaxChars int    `json:"max_chars"`
}

type IntentContribution struct {
	Phrases []string          `json:"phrases"`
	Action  domain.ViewAction `json:"action"`
}

type CardContribution struct {
	ID    string `json:"id"`
	Slot  string `json:"slot"`
	View  string `json:"view"`
	Order int    `json:"order,omitempty"`
}

type PageContribution struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Icon    string `json:"icon,omitempty"`
	View    string `json:"view,omitempty"`
	Entry   string `json:"entry,omitempty"`
	Sidebar bool   `json:"sidebar,omitempty"`
}

type BlockContribution struct {
	Name  string          `json:"name"`
	Title string          `json:"title"`
	Entry string          `json:"entry"`
	Props json.RawMessage `json:"props"`
}

type ToolContribution struct {
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Risk        domain.PageToolRisk `json:"risk"`
	Parameters  json.RawMessage     `json:"parameters,omitempty"`
	Pages       []string            `json:"pages"`
	Action      domain.ViewAction   `json:"action"`
}

type ThemeContribution struct {
	ID     string          `json:"id"`
	Name   string          `json:"name"`
	Accent string          `json:"accent"`
	Orb    json.RawMessage `json:"orb,omitempty"`
}

type EvalContribution struct {
	File string `json:"file"`
}

// HookEvents are the harness events of spec §4.5.
var HookEvents = []string{
	"session.start", "turn.user", "turn.done", "tool.before", "tool.after",
	"task.done", "goal.opened", "goal.done", "feed.posted",
}

// TriggerKinds are the trigger kinds of spec §4.6.
var TriggerKinds = []string{
	"cron", "interval", "once", "file_watch", "url_watch", "session_finished", "webhook",
}

var (
	idPattern       = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,47}$`)
	builtinPattern  = regexp.MustCompile(`^orb\.[a-z0-9][a-z0-9-]{0,40}$`)
	contribPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,47}$`)
	toolNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	accentPattern   = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
)

// Parse decodes a manifest. Unknown keys are refused, the same rule as
// json.Decoder DisallowUnknownFields, and every one of them is reported.
// A JSON syntax error includes the line it was found on.
func Parse(data []byte) (Manifest, []domain.PluginProblem) {
	data = bytes.TrimPrefix(bytes.TrimSpace(data), []byte{0xEF, 0xBB, 0xBF})
	if len(data) == 0 {
		return Manifest{}, []domain.PluginProblem{problem(manifestFile, 0, "The manifest is empty.", "Write orb-plugin.json with spec set to 1.")}
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil || top == nil {
		if err == nil {
			return Manifest{}, []domain.PluginProblem{problem(manifestFile, 1, "The manifest must be a JSON object.", "Start it with { and set spec to 1.")}
		}
		return Manifest{}, []domain.PluginProblem{jsonProblem(manifestFile, data, err)}
	}
	problems := walkUnknown(manifestFile, data, top, manifestShape)
	m, more := decodeManifest(data, top)
	problems = append(problems, more...)
	problems = append(problems, validateManifest(m, data)...)
	return m, problems
}

func decodeManifest(data []byte, top map[string]json.RawMessage) (Manifest, []domain.PluginProblem) {
	var m Manifest
	var problems []domain.PluginProblem
	if raw, ok := top["spec"]; ok {
		if err := json.Unmarshal(raw, &m.Spec); err != nil {
			problems = append(problems, jsonProblem(manifestFile, data, err))
		}
	}
	decodeString(data, top, "id", &m.ID, &problems)
	decodeString(data, top, "name", &m.Name, &problems)
	decodeString(data, top, "version", &m.Version, &problems)
	decodeString(data, top, "description", &m.Description, &problems)
	decodeString(data, top, "icon", &m.Icon, &problems)
	decodeString(data, top, "author", &m.Author, &problems)
	if raw, ok := top["engines"]; ok {
		problems = append(problems, decodeStrict(data, raw, &m.Engines)...)
	}
	if raw, ok := top["requires"]; ok {
		problems = append(problems, decodeStrict(data, raw, &m.Requires)...)
	}
	if raw, ok := top["permissions"]; ok {
		problems = append(problems, decodeStrict(data, raw, &m.Permissions)...)
	}
	if raw, ok := top["settings"]; ok {
		if !isJSONObject(raw) {
			problems = append(problems, problem(manifestFile, lineOf(data, "settings"), "Settings must be a JSON object.", "Use a schema with type object and properties."))
		} else {
			m.Settings = raw
		}
	}
	if raw, ok := top["contributes"]; ok {
		c, more := decodeContributions(data, raw)
		m.Contributes = c
		problems = append(problems, more...)
	}
	return m, problems
}

func decodeString(data []byte, top map[string]json.RawMessage, key string, dest *string, problems *[]domain.PluginProblem) {
	raw, ok := top[key]
	if !ok {
		return
	}
	if err := json.Unmarshal(raw, dest); err != nil {
		*problems = append(*problems, jsonProblem(manifestFile, data, err))
	}
}

func decodeStrict(data []byte, raw json.RawMessage, dest any) []domain.PluginProblem {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dest); err != nil {
		if unknownField(err) {
			if err2 := json.Unmarshal(raw, dest); err2 != nil {
				return []domain.PluginProblem{jsonProblem(manifestFile, data, err2)}
			}
			return nil
		}
		return []domain.PluginProblem{jsonProblem(manifestFile, data, err)}
	}
	return nil
}

func decodeContributions(data []byte, raw json.RawMessage) (Contributions, []domain.PluginProblem) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil || top == nil {
		return Contributions{}, []domain.PluginProblem{problem(manifestFile, lineOf(data, "contributes"), "Contributes must be an object.", "Each key is a contribution point from the spec.")}
	}
	var c Contributions
	var problems []domain.PluginProblem
	problems = append(problems, decodeList(data, top, "skills", &c.Skills, skillShape)...)
	problems = append(problems, decodeList(data, top, "connectors", &c.Connectors, connectorShape)...)
	problems = append(problems, decodeList(data, top, "prompts", &c.Prompts, promptShape)...)
	problems = append(problems, decodeList(data, top, "patches", &c.Patches, patchShape)...)
	problems = append(problems, decodeList(data, top, "hooks", &c.Hooks, hookShape)...)
	problems = append(problems, decodeList(data, top, "triggers", &c.Triggers, triggerShape)...)
	problems = append(problems, decodeList(data, top, "agents", &c.Agents, agentShape)...)
	problems = append(problems, decodeList(data, top, "context", &c.Context, contextShape)...)
	problems = append(problems, decodeList(data, top, "intents", &c.Intents, intentShape)...)
	problems = append(problems, decodeList(data, top, "cards", &c.Cards, cardShape)...)
	problems = append(problems, decodeList(data, top, "pages", &c.Pages, pageShape)...)
	problems = append(problems, decodeList(data, top, "blocks", &c.Blocks, blockShape)...)
	problems = append(problems, decodeList(data, top, "tools", &c.Tools, toolShape)...)
	problems = append(problems, decodeList(data, top, "themes", &c.Themes, themeShape)...)
	problems = append(problems, decodeList(data, top, "evals", &c.Evals, evalShape)...)
	return c, problems
}

func decodeList[T any](data []byte, top map[string]json.RawMessage, key string, dest *[]T, _ *keyShape) []domain.PluginProblem {
	raw, ok := top[key]
	if !ok {
		return nil
	}
	var elems []json.RawMessage
	if err := json.Unmarshal(raw, &elems); err != nil {
		return []domain.PluginProblem{problem(manifestFile, lineOf(data, key), fmt.Sprintf("%s must be a list.", key), "Use an array of objects.")}
	}
	var problems []domain.PluginProblem
	out := make([]T, 0, len(elems))
	for _, elem := range elems {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(elem, &obj); err != nil || obj == nil {
			problems = append(problems, problem(manifestFile, lineOf(data, key), fmt.Sprintf("Each %s entry must be an object.", key), "Use the fields the spec shows."))
			continue
		}
		var item T
		if more := decodeStrict(data, elem, &item); len(more) > 0 {
			problems = append(problems, more...)
			continue
		}
		out = append(out, item)
	}
	*dest = out
	return problems
}

func validateManifest(m Manifest, data []byte) []domain.PluginProblem {
	var problems []domain.PluginProblem
	if m.Spec != 1 {
		problems = append(problems, problem(manifestFile, lineOf(data, "spec"), fmt.Sprintf("Set spec to 1. This Orb reads plugin spec 1, not %d.", m.Spec), "spec 1 is the only version this Orb checks."))
	}
	if strings.HasPrefix(m.ID, "orb.") {
		problems = append(problems, problem(manifestFile, lineOf(data, "id"), "orb. is reserved for Orb's own plugins.", "Pick an id that does not start with orb."))
	} else if !idPattern.MatchString(m.ID) {
		problems = append(problems, problem(manifestFile, lineOf(data, "id"), "Use a lowercase id of letters, digits, and dashes, 2 to 48 characters.", "Start with a letter or digit, then letters, digits, or dashes."))
	}
	if strings.TrimSpace(m.Name) == "" {
		problems = append(problems, problem(manifestFile, lineOf(data, "name"), "Give the plugin a name.", "Use a short name, at most 40 characters."))
	} else if utf8.RuneCountInString(m.Name) > 40 {
		problems = append(problems, problem(manifestFile, lineOf(data, "name"), "Keep the name to 40 characters.", "Shorten it."))
	}
	if _, err := parseVersion(m.Version); err != nil {
		problems = append(problems, problem(manifestFile, lineOf(data, "version"), "Use a semantic version like 1.2.0.", "major.minor.patch, with an optional prerelease."))
	}
	if strings.TrimSpace(m.Description) == "" {
		problems = append(problems, problem(manifestFile, lineOf(data, "description"), "Describe what the plugin does for the user, in one sentence.", "Keep it to 120 characters."))
	} else if utf8.RuneCountInString(m.Description) > 120 {
		problems = append(problems, problem(manifestFile, lineOf(data, "description"), "Keep the description to 120 characters.", "One sentence."))
	}
	if utf8.RuneCountInString(m.Author) > 200 {
		problems = append(problems, problem(manifestFile, lineOf(data, "author"), "Keep the author to 200 characters.", "Use a name, not a biography."))
	}
	if m.Engines.Orb != "" {
		if err := validRange(m.Engines.Orb); err != nil {
			problems = append(problems, problem(manifestFile, lineOf(data, "orb"), "engines.orb must be a version range like >=0.9.", "Use comparisons, ^, or ~. Or-ranges are not accepted."))
		}
	}
	seenReq := map[string]bool{}
	for _, req := range m.Requires {
		id, rang, err := splitRequire(req)
		if err != nil {
			problems = append(problems, problem(manifestFile, lineOf(data, "requires"), err.Error(), "Use a plugin id, optionally @range, like orb.voice or focus-timer@^1.0.0."))
			continue
		}
		if id == m.ID {
			problems = append(problems, problem(manifestFile, lineOf(data, "requires"), "A plugin cannot require itself.", "Remove it from requires."))
		}
		if seenReq[id] {
			problems = append(problems, problem(manifestFile, lineOf(data, "requires"), fmt.Sprintf("Require %s once.", id), "Drop the duplicate."))
		}
		seenReq[id] = true
		if rang != "" {
			if err := validRange(rang); err != nil {
				problems = append(problems, problem(manifestFile, lineOf(data, "requires"), fmt.Sprintf("The range on %s is not a version range.", id), "Use >=1.0.0 or ^1.2.0."))
			}
		}
	}
	for _, perm := range m.Permissions {
		if _, err := ParsePermission(perm); err != nil {
			problems = append(problems, problem(manifestFile, lineOf(data, "permissions"), err.Error(), "Use kind or kind:scope, such as window or network:example.com."))
		}
	}
	problems = append(problems, validateContributions(m, data)...)
	return problems
}

func splitRequire(s string) (id, rang string, err error) {
	s = strings.TrimSpace(s)
	id, rang, _ = strings.Cut(s, "@")
	if !idPattern.MatchString(id) && !builtinPattern.MatchString(id) {
		return "", "", fmt.Errorf("%s is not a plugin id.", id)
	}
	return id, strings.TrimSpace(rang), nil
}

func validateContributions(m Manifest, data []byte) []domain.PluginProblem {
	var problems []domain.PluginProblem
	seen := map[string]map[string]bool{}
	take := func(kind, id, label string) {
		if id == "" || !contribPattern.MatchString(id) {
			problems = append(problems, problem(manifestFile, lineOf(data, label), fmt.Sprintf("Give each %s an id of lowercase letters, digits, and dashes.", kind), "Start with a letter or digit."))
			return
		}
		if seen[kind] == nil {
			seen[kind] = map[string]bool{}
		}
		if seen[kind][id] {
			problems = append(problems, problem(manifestFile, lineOf(data, label), fmt.Sprintf("Use the %s id %s only once.", kind, id), "Rename the duplicate."))
		}
		seen[kind][id] = true
	}
	for _, skill := range m.Contributes.Skills {
		if strings.TrimSpace(skill.Path) == "" {
			problems = append(problems, problem(manifestFile, lineOf(data, "skills"), "Name the skill folder.", "Point path at a folder that contains SKILL.md."))
		}
	}
	for _, c := range m.Contributes.Connectors {
		take("connector", c.ID, "connectors")
		switch {
		case c.Command != "" && c.URL != "":
			problems = append(problems, problem(manifestFile, lineOf(data, "connectors"), fmt.Sprintf("Connector %s has both a command and a url.", c.ID), "Use a local command or a remote url, not both."))
		case c.Command == "" && c.URL == "":
			problems = append(problems, problem(manifestFile, lineOf(data, "connectors"), fmt.Sprintf("Give connector %s a command or a url.", c.ID), "A command stays inside the plugin folder. A url is https, or http on this machine."))
		}
		if c.Secret != "" && !secretPattern.MatchString(c.Secret) {
			problems = append(problems, problem(manifestFile, lineOf(data, "secret"), "Name the Keychain entry with letters, digits, dots, or dashes.", "secrets:<entry> uses that name."))
		}
	}
	replaces := 0
	for _, p := range m.Contributes.Prompts {
		slot, ok := LookupSlot(p.Slot)
		if !ok {
			problems = append(problems, problem(manifestFile, lineOf(data, "slot"), fmt.Sprintf("Unknown prompt slot %q.", p.Slot), "Use voice.persona, voice.instructions, agent.main, agent.worker, surface.writing, or memory.consolidate."))
		}
		if strings.TrimSpace(p.File) == "" {
			problems = append(problems, problem(manifestFile, lineOf(data, "prompts"), "Name the prompt file.", "Point file at a Markdown file in the plugin folder."))
		}
		switch p.Mode {
		case "":
		case "replace":
			replaces++
			if ok && !slot.Replace {
				problems = append(problems, problem(manifestFile, lineOf(data, "mode"), fmt.Sprintf("Only voice.persona can be replaced, not %s.", p.Slot), "Leave mode off to append the fragment."))
			}
		default:
			problems = append(problems, problem(manifestFile, lineOf(data, "mode"), fmt.Sprintf("Unknown prompt mode %q.", p.Mode), "Use replace on voice.persona, or leave mode off."))
		}
	}
	if replaces > 1 {
		problems = append(problems, problem(manifestFile, lineOf(data, "mode"), "Only one fragment can replace the voice persona.", "Keep a single replace on voice.persona."))
	}
	for _, p := range m.Contributes.Patches {
		if !idPattern.MatchString(p.Plugin) && !builtinPattern.MatchString(p.Plugin) {
			problems = append(problems, problem(manifestFile, lineOf(data, "patches"), fmt.Sprintf("%s is not a plugin id to patch.", p.Plugin), "Name a built-in plugin, such as orb.voice."))
		}
		if p.Plugin == m.ID {
			problems = append(problems, problem(manifestFile, lineOf(data, "patches"), "A plugin does not patch its own settings.", "Change settings on the plugin itself."))
		}
		if len(p.Settings) == 0 {
			problems = append(problems, problem(manifestFile, lineOf(data, "patches"), fmt.Sprintf("Name a setting to change on %s.", p.Plugin), "settings is an object of keys and values."))
		}
	}
	for _, h := range m.Contributes.Hooks {
		if !contains(HookEvents, h.Event) {
			problems = append(problems, problem(manifestFile, lineOf(data, "event"), fmt.Sprintf("Unknown hook event %q.", h.Event), "Use an event from spec §4.5, such as tool.before."))
		}
		if strings.TrimSpace(h.Command) == "" {
			problems = append(problems, problem(manifestFile, lineOf(data, "hooks"), "Name the hook command.", "Point command at a program inside the plugin folder."))
		}
		if h.TimeoutMS != nil {
			ms := *h.TimeoutMS
			limit := 10000
			if h.Event == "turn.user" {
				limit = 300
			}
			if ms < 100 || ms > limit {
				hint := "Use 100 to 10000 milliseconds."
				if h.Event == "turn.user" {
					hint = "turn.user must finish within 300 milliseconds."
				}
				problems = append(problems, problem(manifestFile, lineOf(data, "timeout_ms"), fmt.Sprintf("timeout_ms for %s must be from 100 to %d.", h.Event, limit), hint))
			}
		}
	}
	for _, tr := range m.Contributes.Triggers {
		take("trigger", tr.ID, "triggers")
		if !contains(TriggerKinds, tr.Kind) {
			problems = append(problems, problem(manifestFile, lineOf(data, "kind"), fmt.Sprintf("Unknown trigger kind %q.", tr.Kind), "Use cron, interval, once, file_watch, url_watch, session_finished, or webhook."))
		}
		if strings.TrimSpace(tr.Prompt) == "" {
			problems = append(problems, problem(manifestFile, lineOf(data, "prompt"), fmt.Sprintf("Give trigger %s a prompt.", tr.ID), "Say what Orb should do when it fires."))
		}
		if msg := triggerSpec(tr); msg != "" {
			problems = append(problems, problem(manifestFile, lineOf(data, "spec"), msg, "Match the kind: five cron fields, a duration, a time, a path, an https URL, or a session state."))
		}
	}
	for _, a := range m.Contributes.Agents {
		take("agent", a.ID, "agents")
		if strings.TrimSpace(a.Name) == "" || utf8.RuneCountInString(a.Name) > 40 {
			problems = append(problems, problem(manifestFile, lineOf(data, "agents"), fmt.Sprintf("Give agent %s a name of at most 40 characters.", a.ID), "This is the name the user reads."))
		}
		if strings.TrimSpace(a.Instructions) == "" {
			problems = append(problems, problem(manifestFile, lineOf(data, "instructions"), fmt.Sprintf("Point agent %s at an instructions file.", a.ID), "Use a Markdown file in the plugin folder."))
		}
		if a.Tools != "read-only" && a.Tools != "default" {
			problems = append(problems, problem(manifestFile, lineOf(data, "tools"), fmt.Sprintf("Agent %s tools must be read-only or default.", a.ID), "read-only never writes. default is the goal's own ceiling."))
		}
		if utf8.RuneCountInString(a.Model) > 80 {
			problems = append(problems, problem(manifestFile, lineOf(data, "model"), "Keep the model name to 80 characters.", "Use a worker model Orb can pick."))
		}
	}
	for _, c := range m.Contributes.Context {
		take("context", c.ID, "context")
		if !toolNamePattern.MatchString(c.Tool) {
			problems = append(problems, problem(manifestFile, lineOf(data, "tool"), fmt.Sprintf("Name a tool for context %s.", c.ID), "Use the plugin's own connector tool."))
		}
		if c.Every != "turn" && c.Every != "session" {
			problems = append(problems, problem(manifestFile, lineOf(data, "every"), fmt.Sprintf("Context %s runs every turn or every session.", c.ID), "Use turn or session."))
		}
		if c.MaxChars < 1 || c.MaxChars > 1500 {
			problems = append(problems, problem(manifestFile, lineOf(data, "max_chars"), fmt.Sprintf("Cap context %s at 1500 characters.", c.ID), "Set max_chars between 1 and 1500."))
		}
	}
	for _, intent := range m.Contributes.Intents {
		phrases := 0
		for _, phrase := range intent.Phrases {
			if strings.TrimSpace(phrase) != "" {
				phrases++
			}
		}
		if phrases == 0 {
			problems = append(problems, problem(manifestFile, lineOf(data, "phrases"), "Give the intent at least one phrase.", "Use the words a person would say."))
		}
		problems = append(problems, actionProblems(data, intent.Action)...)
	}
	for _, card := range m.Contributes.Cards {
		take("card", card.ID, "cards")
		if card.Slot != string(domain.SlotHomeBoard) && card.Slot != string(domain.SlotPluginDetail) {
			problems = append(problems, problem(manifestFile, lineOf(data, "slot"), fmt.Sprintf("Card %s must use home.board or plugin.detail.", card.ID), "A page of its own is a pages entry."))
		}
		if strings.TrimSpace(card.View) == "" {
			problems = append(problems, problem(manifestFile, lineOf(data, "view"), fmt.Sprintf("Point card %s at a view file.", card.ID), "Use a JSON file under ui/."))
		}
	}
	for _, page := range m.Contributes.Pages {
		take("page", page.ID, "pages")
		if strings.TrimSpace(page.Title) == "" || utf8.RuneCountInString(page.Title) > 40 {
			problems = append(problems, problem(manifestFile, lineOf(data, "title"), fmt.Sprintf("Give page %s a title of at most 40 characters.", page.ID), "This is the sidebar label."))
		}
		switch {
		case page.View != "" && page.Entry != "":
			problems = append(problems, problem(manifestFile, lineOf(data, "pages"), fmt.Sprintf("Page %s has both a view and an entry.", page.ID), "Use an Orb View or one HTML file, not both."))
		case page.View == "" && page.Entry == "":
			problems = append(problems, problem(manifestFile, lineOf(data, "pages"), fmt.Sprintf("Point page %s at a view or an entry.", page.ID), "view is an Orb View. entry is one HTML file."))
		}
	}
	for _, block := range m.Contributes.Blocks {
		take("block", block.Name, "blocks")
		if strings.TrimSpace(block.Title) == "" || utf8.RuneCountInString(block.Title) > 40 {
			problems = append(problems, problem(manifestFile, lineOf(data, "title"), fmt.Sprintf("Give widget %s a title of at most 40 characters.", block.Name), "The window shows this when the plugin is off."))
		}
		if strings.TrimSpace(block.Entry) == "" {
			problems = append(problems, problem(manifestFile, lineOf(data, "entry"), fmt.Sprintf("Point widget %s at an HTML file.", block.Name), "One file, inline CSS and JavaScript."))
		}
		if len(bytes.TrimSpace(block.Props)) == 0 {
			problems = append(problems, problem(manifestFile, lineOf(data, "props"), fmt.Sprintf("Declare a props schema for %s.", block.Name), "Use {\"type\":\"object\"} when the widget takes any object."))
		}
	}
	seenTool := map[string]bool{}
	for _, tool := range m.Contributes.Tools {
		if !toolNamePattern.MatchString(tool.Name) {
			problems = append(problems, problem(manifestFile, lineOf(data, "tools"), fmt.Sprintf("Tool name %q must be lowercase words with underscores.", tool.Name), "Start with a letter. Digits and underscores may follow."))
		}
		if seenTool[tool.Name] {
			problems = append(problems, problem(manifestFile, lineOf(data, "tools"), fmt.Sprintf("Use the tool name %s only once.", tool.Name), "Rename the duplicate."))
		}
		seenTool[tool.Name] = true
		if strings.TrimSpace(tool.Description) == "" {
			problems = append(problems, problem(manifestFile, lineOf(data, "description"), fmt.Sprintf("Describe tool %s.", tool.Name), "One sentence, what Orb uses it for."))
		}
		switch tool.Risk {
		case domain.PageRead, domain.PageWrite, domain.PageDestructive:
		default:
			problems = append(problems, problem(manifestFile, lineOf(data, "risk"), fmt.Sprintf("Tool %s risk must be read, write, or destructive.", tool.Name), "read runs freely. write answers the user. destructive asks aloud."))
		}
		if len(tool.Pages) == 0 {
			problems = append(problems, problem(manifestFile, lineOf(data, "pages"), fmt.Sprintf("Name the pages tool %s is offered on.", tool.Name), "Use *, /, or /x/"+m.ID+"/"+tool.Name+"."))
		}
		for _, page := range tool.Pages {
			if page != "*" && (!strings.HasPrefix(page, "/") || strings.Contains(page, "..")) {
				problems = append(problems, problem(manifestFile, lineOf(data, "pages"), fmt.Sprintf("Page %q is not a path tool %s can use.", page, tool.Name), "Use *, or a path that starts with /."))
			}
		}
		problems = append(problems, actionProblems(data, tool.Action)...)
	}
	for _, theme := range m.Contributes.Themes {
		take("theme", theme.ID, "themes")
		if strings.TrimSpace(theme.Name) == "" || utf8.RuneCountInString(theme.Name) > 40 {
			problems = append(problems, problem(manifestFile, lineOf(data, "themes"), fmt.Sprintf("Give theme %s a name of at most 40 characters.", theme.ID), "This is the name in Appearance."))
		}
		switch {
		case theme.Accent == "" && len(bytes.TrimSpace(theme.Orb)) == 0:
			problems = append(problems, problem(manifestFile, lineOf(data, "themes"), fmt.Sprintf("Give theme %s an accent or an Orb profile.", theme.ID), "accent is #RRGGBB. orb is a design profile."))
		case theme.Accent != "" && !accentPattern.MatchString(theme.Accent):
			problems = append(problems, problem(manifestFile, lineOf(data, "accent"), fmt.Sprintf("Theme %s accent must be #RRGGBB.", theme.ID), "One color. The window derives the ramp."))
		}
	}
	for _, ev := range m.Contributes.Evals {
		if strings.TrimSpace(ev.File) == "" {
			problems = append(problems, problem(manifestFile, lineOf(data, "evals"), "Name the eval file.", "Use a JSONL file under evals/."))
		}
	}
	return problems
}

func triggerSpec(tr TriggerContribution) string {
	spec := strings.TrimSpace(tr.Spec)
	switch tr.Kind {
	case "cron":
		if len(strings.Fields(spec)) != 5 {
			return fmt.Sprintf("Trigger %s needs five cron fields.", tr.ID)
		}
	case "interval":
		if _, err := parseEvery(spec); err != nil {
			return fmt.Sprintf("Trigger %s needs an interval like 30m.", tr.ID)
		}
	case "once":
		if !validTimestamp(spec) {
			return fmt.Sprintf("Trigger %s needs an RFC 3339 time.", tr.ID)
		}
	case "file_watch":
		if spec == "" {
			return fmt.Sprintf("Trigger %s needs a path to watch.", tr.ID)
		}
	case "url_watch":
		if !strings.HasPrefix(spec, "https://") {
			return fmt.Sprintf("Trigger %s needs an https URL.", tr.ID)
		}
	case "session_finished":
		state, _, _ := strings.Cut(spec, ":")
		state = strings.TrimSpace(state)
		if state != "finished" && state != "waiting" && state != "failed" {
			return fmt.Sprintf("Trigger %s fires on finished, waiting, or failed.", tr.ID)
		}
	case "webhook":
		if spec == "" {
			return fmt.Sprintf("Trigger %s needs a webhook name.", tr.ID)
		}
	}
	return ""
}

func actionProblems(data []byte, action domain.ViewAction) []domain.PluginProblem {
	node := domain.ViewNode{Type: "button", Text: "Run", Action: &action}
	var problems []domain.PluginProblem
	for _, item := range domain.ValidateView(node) {
		if !strings.HasPrefix(item.Path, "action") {
			continue
		}
		problems = append(problems, problem(manifestFile, lineOf(data, "action"), item.Message, "At "+item.Path+"."))
	}
	return problems
}

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func isJSONObject(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	return len(raw) > 0 && raw[0] == '{'
}

var secretPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
