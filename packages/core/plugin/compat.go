package plugin

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"orb.local/core/domain"
)

// Import maps a foreign plugin folder onto an Orb manifest (spec §9).
// What Orb cannot run is a problem, not a silent drop. Permissions are
// filled from what the mapped contributions need.
//
// Formats checked against the current docs on 2026-12-13:
//   - Claude Code plugin.json: https://code.claude.com/docs/en/plugins/manifest-reference
//   - Claude Code components: https://code.claude.com/docs/en/plugins/components
//   - Claude Code hooks: https://code.claude.com/docs/en/hooks
//   - Agent Skills: https://agentskills.io/specification
//   - Gemini CLI extensions: https://geminicli.com/docs/extensions/reference/
//     (page dated 25 Nov 2026)
func Import(fsys fs.FS) (Manifest, []domain.PluginProblem) {
	if _, err := fs.Stat(fsys, path.Join(".claude-plugin", "plugin.json")); err == nil {
		return importClaude(fsys)
	}
	if _, err := fs.Stat(fsys, "gemini-extension.json"); err == nil {
		return importGemini(fsys)
	}
	if files := findSkillMarkdown(fsys); len(files) > 0 {
		return importSkills(fsys, files)
	}
	return Manifest{}, []domain.PluginProblem{problem("", 0,
		"This folder is not a Claude Code plugin, an Agent Skill, or a Gemini CLI extension.",
		"Use orb-plugin.json, or one of those layouts.")}
}

// claudeHookEvent maps the Claude events Orb can run. Other events are
// problems. https://code.claude.com/docs/en/hooks
var claudeHookEvent = map[string]string{
	"PreToolUse":       "tool.before",
	"PostToolUse":      "tool.after",
	"UserPromptSubmit": "turn.user",
	"SessionStart":     "session.start",
	"Stop":             "turn.done",
}

func importClaude(fsys fs.FS) (Manifest, []domain.PluginProblem) {
	const file = ".claude-plugin/plugin.json"
	data, err := readInside(fsys, file)
	if err != nil {
		message, hint := asProblem(file, err)
		return Manifest{}, []domain.PluginProblem{problem(file, 0, message, hint)}
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil || top == nil {
		return Manifest{}, []domain.PluginProblem{problem(file, 0, "Claude's plugin.json is not a JSON object.", "Fix the syntax. name is the required field.")}
	}
	var problems []domain.PluginProblem
	var dto struct {
		Name        string          `json:"name"`
		DisplayName string          `json:"displayName"`
		Version     string          `json:"version"`
		Description string          `json:"description"`
		Author      json.RawMessage `json:"author"`
	}
	_ = json.Unmarshal(data, &dto)
	id := strings.TrimSpace(dto.Name)
	if id == "" {
		problems = append(problems, problem(file, 0, "Claude's plugin.json needs a name.", "name is the plugin identifier."))
		id = "imported-plugin"
	}
	if !idPattern.MatchString(id) {
		slugged := slugID(id)
		if slugged == "" {
			slugged = "imported-plugin"
		}
		problems = append(problems, problem(file, 0, "Orb named this plugin "+slugged+".", "Claude names can be wider than an Orb id. The id uses lowercase letters, digits, and dashes."))
		id = slugged
	}
	name := strings.TrimSpace(dto.DisplayName)
	if name == "" {
		name = id
	}
	version := strings.TrimSpace(dto.Version)
	if version == "" {
		version = "0.0.0"
	} else if _, err := parseVersion(version); err != nil {
		problems = append(problems, problem(file, 0, "Orb needs a semantic version. This one was kept as 0.0.0.", "Use major.minor.patch."))
		version = "0.0.0"
	}
	description := strings.TrimSpace(dto.Description)
	if description == "" {
		description = "Imported from Claude Code."
	}
	manifest := Manifest{
		Spec:        1,
		ID:          id,
		Name:        clip(name, 40),
		Version:     version,
		Description: clip(description, 120),
		Author:      clip(claudeAuthor(dto.Author), 200),
	}
	manifest.Contributes.Skills = claudeSkills(fsys, top["skills"])
	manifest.Contributes.Connectors = claudeConnectors(fsys, top["mcpServers"], &problems)
	manifest.Contributes.Hooks = claudeHookList(fsys, top["hooks"], &problems)
	problems = append(problems, claudeUnmapped(fsys, top)...)
	return finishImport(manifest), problems
}

func claudeAuthor(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	if raw[0] == '"' {
		var name string
		if json.Unmarshal(raw, &name) == nil {
			return name
		}
	}
	var obj struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		return obj.Name
	}
	return ""
}

func claudeSkills(fsys fs.FS, raw json.RawMessage) []SkillContribution {
	seen := map[string]bool{}
	var out []string
	add := func(dir string) {
		dir = strings.TrimSpace(dir)
		dir = strings.TrimPrefix(dir, "./")
		if dir == "" {
			dir = "."
		}
		if seen[dir] {
			return
		}
		seen[dir] = true
		out = append(out, dir)
	}
	if entries, err := fs.ReadDir(fsys, "skills"); err == nil {
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			if entry.IsDir() {
				names = append(names, entry.Name())
			}
		}
		sort.Strings(names)
		for _, name := range names {
			dir := path.Join("skills", name)
			if _, err := fs.Stat(fsys, path.Join(dir, "SKILL.md")); err == nil {
				add(dir)
			}
		}
	}
	for _, dir := range skillDirsFromManifest(raw) {
		for _, expanded := range expandSkillDir(fsys, dir) {
			add(expanded)
		}
	}
	if len(out) == 0 {
		if _, err := fs.Stat(fsys, "SKILL.md"); err == nil {
			add(".")
		}
	}
	skills := make([]SkillContribution, 0, len(out))
	for _, dir := range out {
		skills = append(skills, SkillContribution{Path: dir})
	}
	return skills
}

func skillDirsFromManifest(raw json.RawMessage) []string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	if raw[0] == '"' {
		var one string
		if json.Unmarshal(raw, &one) != nil {
			return nil
		}
		return []string{one}
	}
	var many []string
	if json.Unmarshal(raw, &many) != nil {
		return nil
	}
	return many
}

func expandSkillDir(fsys fs.FS, dir string) []string {
	dir = strings.TrimSpace(dir)
	dir = strings.TrimPrefix(dir, "./")
	if dir == "" {
		dir = "."
	}
	skillFile := "SKILL.md"
	readAt := dir
	if dir != "." {
		skillFile = path.Join(dir, "SKILL.md")
	} else {
		readAt = "."
	}
	if _, err := fs.Stat(fsys, skillFile); err == nil {
		return []string{dir}
	}
	entries, err := fs.ReadDir(fsys, readAt)
	if err != nil {
		return nil
	}
	var out []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		child := entry.Name()
		if dir != "." {
			child = path.Join(dir, entry.Name())
		}
		if _, err := fs.Stat(fsys, path.Join(child, "SKILL.md")); err == nil {
			out = append(out, child)
		}
	}
	sort.Strings(out)
	return out
}

func claudeConnectors(fsys fs.FS, manifestRaw json.RawMessage, problems *[]domain.PluginProblem) []ConnectorContribution {
	servers := map[string]json.RawMessage{}
	if data, err := readInside(fsys, ".mcp.json"); err == nil {
		for name, raw := range serverMap(data) {
			servers[name] = raw
		}
	}
	mergeManifestServers(fsys, servers, manifestRaw, problems)
	names := make([]string, 0, len(servers))
	for name := range servers {
		names = append(names, name)
	}
	sort.Strings(names)
	var out []ConnectorContribution
	for _, name := range names {
		connector, ok := connectorFromServer(name, servers[name], "${CLAUDE_PLUGIN_ROOT}", problems)
		if ok {
			out = append(out, connector)
		}
	}
	return out
}

func mergeManifestServers(fsys fs.FS, servers map[string]json.RawMessage, raw json.RawMessage, problems *[]domain.PluginProblem) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return
	}
	switch raw[0] {
	case '"':
		var file string
		if json.Unmarshal(raw, &file) != nil {
			return
		}
		loadServerFile(fsys, servers, file, problems)
	case '{':
		for name, item := range serverMap(raw) {
			servers[name] = item
		}
	case '[':
		var items []json.RawMessage
		if json.Unmarshal(raw, &items) != nil {
			return
		}
		for _, item := range items {
			item = bytes.TrimSpace(item)
			if len(item) == 0 {
				continue
			}
			if item[0] == '"' {
				var file string
				if json.Unmarshal(item, &file) == nil {
					loadServerFile(fsys, servers, file, problems)
				}
				continue
			}
			for name, server := range serverMap(item) {
				servers[name] = server
			}
		}
	}
}

func loadServerFile(fsys fs.FS, servers map[string]json.RawMessage, file string, problems *[]domain.PluginProblem) {
	file = strings.TrimSpace(file)
	lower := strings.ToLower(file)
	if strings.HasSuffix(lower, ".mcpb") || strings.HasSuffix(lower, ".dxt") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") {
		*problems = append(*problems, problem(file, 0, "Orb does not load a packaged MCP bundle.", "Point the connector at a program inside the plugin folder, or at an https URL."))
		return
	}
	data, err := readInside(fsys, strings.TrimPrefix(file, "./"))
	if err != nil {
		message, hint := asProblem(file, err)
		*problems = append(*problems, problem(file, 0, message, hint))
		return
	}
	for name, raw := range serverMap(data) {
		servers[name] = raw
	}
}

func serverMap(data []byte) map[string]json.RawMessage {
	var top map[string]json.RawMessage
	if json.Unmarshal(data, &top) != nil || top == nil {
		return nil
	}
	if raw, ok := top["mcpServers"]; ok {
		var inner map[string]json.RawMessage
		if json.Unmarshal(raw, &inner) == nil && inner != nil {
			return inner
		}
	}
	return top
}

func connectorFromServer(name string, raw json.RawMessage, token string, problems *[]domain.PluginProblem) (ConnectorContribution, bool) {
	id := name
	if !contribPattern.MatchString(id) {
		id = slugID(name)
		if id == "" {
			*problems = append(*problems, problem("", 0, "Connector "+name+" is not an Orb id.", "Use lowercase letters, digits, and dashes."))
			return ConnectorContribution{}, false
		}
		*problems = append(*problems, problem("", 0, "Orb named connector "+name+" as "+id+".", "Connector ids use lowercase letters, digits, and dashes."))
	}
	var dto struct {
		Command string            `json:"command"`
		Args    []string          `json:"args"`
		Env     map[string]string `json:"env"`
		URL     string            `json:"url"`
		HTTPURL string            `json:"httpUrl"`
	}
	if json.Unmarshal(raw, &dto) != nil {
		*problems = append(*problems, problem("", 0, "Connector "+id+" is not an object.", "Give it a command or a url."))
		return ConnectorContribution{}, false
	}
	dto.Command = rewriteRoot(dto.Command, token)
	for i, arg := range dto.Args {
		dto.Args[i] = rewriteRoot(arg, token)
	}
	for key, value := range dto.Env {
		dto.Env[key] = rewriteRoot(value, token)
	}
	remote := strings.TrimSpace(dto.URL)
	if remote == "" {
		remote = strings.TrimSpace(dto.HTTPURL)
	}
	if dto.Command != "" && remote != "" {
		*problems = append(*problems, problem("", 0, "Connector "+id+" has both a command and a url.", "Orb uses one of them. The command was kept."))
		remote = ""
	}
	if dto.Command != "" {
		if !strings.Contains(dto.Command, "/") {
			*problems = append(*problems, problem("", 0, "Orb runs a connector from a program inside the plugin folder. "+dto.Command+" is outside it.", "Ship the program in the folder and point command at that file."))
		}
		return ConnectorContribution{ID: id, Command: dto.Command, Args: dto.Args, Env: dto.Env}, true
	}
	if remote != "" {
		return ConnectorContribution{ID: id, URL: remote}, true
	}
	*problems = append(*problems, problem("", 0, "Connector "+id+" has no command or url.", "Give a program inside the folder, or an https URL."))
	return ConnectorContribution{}, false
}

func rewriteRoot(value, token string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 2 {
		if (value[0] == '"' && value[len(value)-1] == '"') || (value[0] == '\'' && value[len(value)-1] == '\'') {
			value = strings.TrimSpace(value[1 : len(value)-1])
		}
	}
	if token != "" {
		value = strings.ReplaceAll(value, token, ".")
	}
	value = strings.ReplaceAll(value, "${/}", "/")
	value = strings.ReplaceAll(value, "\\", "/")
	for strings.Contains(value, "//") {
		value = strings.ReplaceAll(value, "//", "/")
	}
	if strings.HasPrefix(value, "/") || path.IsAbs(value) {
		return value
	}
	value = strings.TrimPrefix(value, "./")
	if value == "." || value == "" {
		return ""
	}
	return path.Clean(value)
}

func claudeHookList(fsys fs.FS, manifestRaw json.RawMessage, problems *[]domain.PluginProblem) []HookContribution {
	var out []HookContribution
	if data, err := readInside(fsys, "hooks/hooks.json"); err == nil {
		out = append(out, decodeClaudeHooks("hooks/hooks.json", data, true, problems)...)
	}
	out = append(out, claudeManifestHooks(fsys, manifestRaw, problems)...)
	return out
}

func claudeManifestHooks(fsys fs.FS, raw json.RawMessage, problems *[]domain.PluginProblem) []HookContribution {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	switch raw[0] {
	case '"':
		var file string
		if json.Unmarshal(raw, &file) != nil {
			return nil
		}
		file = strings.TrimPrefix(strings.TrimSpace(file), "./")
		data, err := readInside(fsys, file)
		if err != nil {
			message, hint := asProblem(file, err)
			*problems = append(*problems, problem(file, 0, message, hint))
			return nil
		}
		return decodeClaudeHooks(file, data, true, problems)
	case '{':
		return decodeClaudeHooks(".claude-plugin/plugin.json", raw, false, problems)
	case '[':
		var items []json.RawMessage
		if json.Unmarshal(raw, &items) != nil {
			return nil
		}
		var out []HookContribution
		for _, item := range items {
			out = append(out, claudeManifestHooks(fsys, item, problems)...)
		}
		return out
	default:
		return nil
	}
}

func decodeClaudeHooks(file string, data []byte, wrapped bool, problems *[]domain.PluginProblem) []HookContribution {
	var top map[string]json.RawMessage
	if json.Unmarshal(data, &top) != nil || top == nil {
		*problems = append(*problems, problem(file, 0, "The hooks file is not a JSON object.", "Use {\"hooks\": {\"PreToolUse\": [...]}}."))
		return nil
	}
	if raw, ok := top["modules"]; ok && presentJSON(raw) {
		*problems = append(*problems, problem(file, 0, "Orb does not run Claude mods.", "A module under hooks is JavaScript inside Claude Code. Use a command hook."))
	}
	events := top
	if raw, ok := top["hooks"]; ok {
		var inner map[string]json.RawMessage
		if json.Unmarshal(raw, &inner) != nil || inner == nil {
			*problems = append(*problems, problem(file, 0, "hooks must be an object of events.", "Each event is a list of matcher groups."))
			return nil
		}
		events = inner
	} else if wrapped {
		*problems = append(*problems, problem(file, 0, "A hooks file wraps its events in a hooks object.", "Use {\"hooks\": {\"PreToolUse\": [...]}}."))
		return nil
	}
	names := make([]string, 0, len(events))
	for name := range events {
		if name == "modules" {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	var out []HookContribution
	for _, event := range names {
		mapped, ok := claudeHookEvent[event]
		if !ok {
			*problems = append(*problems, problem(file, 0, "Orb does not run the Claude hook event "+event+".", "Use PreToolUse, PostToolUse, UserPromptSubmit, SessionStart, or Stop."))
			continue
		}
		var groups []struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Type    string `json:"type"`
				Command string `json:"command"`
			} `json:"hooks"`
		}
		if json.Unmarshal(events[event], &groups) != nil {
			*problems = append(*problems, problem(file, 0, "The "+event+" hook is not a list of matcher groups.", "Each group has matcher and hooks."))
			continue
		}
		for _, group := range groups {
			for _, hook := range group.Hooks {
				kind := strings.TrimSpace(hook.Type)
				if kind == "" {
					kind = "command"
				}
				if kind != "command" {
					*problems = append(*problems, problem(file, 0, "Orb runs command hooks only. This "+event+" hook is "+kind+".", "Use type command."))
					continue
				}
				command := rewriteRoot(hook.Command, "${CLAUDE_PLUGIN_ROOT}")
				if command == "" {
					*problems = append(*problems, problem(file, 0, "The "+event+" hook has no command.", "Point command at a program inside the plugin folder."))
					continue
				}
				out = append(out, HookContribution{Event: mapped, Match: group.Matcher, Command: command})
			}
		}
	}
	return out
}

func claudeUnmapped(fsys fs.FS, top map[string]json.RawMessage) []domain.PluginProblem {
	var problems []domain.PluginProblem
	if presentJSON(top["commands"]) || hasEntries(fsys, "commands") {
		problems = append(problems, problem("commands", 0, "Orb does not run Claude slash commands.", "Move the steps into a skill."))
	}
	if presentJSON(top["agents"]) || hasEntries(fsys, "agents") {
		problems = append(problems, problem("agents", 0, "Orb does not run Claude sub-agents.", "A worker preset is an agents entry in orb-plugin.json, with instructions in the folder."))
	}
	if presentJSON(top["lspServers"]) || fileExists(fsys, ".lsp.json") {
		problems = append(problems, problem(".lsp.json", 0, "Orb does not run a Claude language server.", "Remove lspServers."))
	}
	for _, key := range []string{"outputStyles", "workflows", "channels"} {
		if presentJSON(top[key]) {
			problems = append(problems, problem(".claude-plugin/plugin.json", 0, "Orb does not run Claude "+key+".", "Remove it. Orb kept the skills, connectors, and command hooks."))
		}
	}
	return problems
}

func importGemini(fsys fs.FS) (Manifest, []domain.PluginProblem) {
	const file = "gemini-extension.json"
	data, err := readInside(fsys, file)
	if err != nil {
		message, hint := asProblem(file, err)
		return Manifest{}, []domain.PluginProblem{problem(file, 0, message, hint)}
	}
	var dto struct {
		Name            string                     `json:"name"`
		Version         string                     `json:"version"`
		Description     string                     `json:"description"`
		MCPServers      map[string]json.RawMessage `json:"mcpServers"`
		ContextFileName string                     `json:"contextFileName"`
		ExcludeTools    json.RawMessage            `json:"excludeTools"`
		Settings        json.RawMessage            `json:"settings"`
		Plan            json.RawMessage            `json:"plan"`
		Themes          json.RawMessage            `json:"themes"`
	}
	if json.Unmarshal(data, &dto) != nil {
		return Manifest{}, []domain.PluginProblem{problem(file, 0, "gemini-extension.json is not a JSON object.", "Set name, version, and mcpServers.")}
	}
	var problems []domain.PluginProblem
	id := strings.TrimSpace(dto.Name)
	if id == "" {
		problems = append(problems, problem(file, 0, "The Gemini extension needs a name.", "name is how the CLI refers to it."))
		id = "imported-plugin"
	}
	if !idPattern.MatchString(id) {
		slugged := slugID(id)
		if slugged == "" {
			slugged = "imported-plugin"
		}
		problems = append(problems, problem(file, 0, "Orb named this plugin "+slugged+".", "Use lowercase letters, digits, and dashes."))
		id = slugged
	}
	version := strings.TrimSpace(dto.Version)
	if version == "" {
		version = "0.0.0"
	} else if _, err := parseVersion(version); err != nil {
		problems = append(problems, problem(file, 0, "Orb needs a semantic version. This one was kept as 0.0.0.", "Use major.minor.patch."))
		version = "0.0.0"
	}
	description := strings.TrimSpace(dto.Description)
	if description == "" {
		description = "Imported from a Gemini CLI extension."
	}
	manifest := Manifest{
		Spec:        1,
		ID:          id,
		Name:        clip(id, 40),
		Version:     version,
		Description: clip(description, 120),
	}
	names := make([]string, 0, len(dto.MCPServers))
	for name := range dto.MCPServers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		connector, ok := connectorFromServer(name, dto.MCPServers[name], "${extensionPath}", &problems)
		if ok {
			manifest.Contributes.Connectors = append(manifest.Contributes.Connectors, connector)
		}
	}
	contextFile := strings.TrimSpace(dto.ContextFileName)
	if contextFile == "" {
		if fileExists(fsys, "GEMINI.md") {
			contextFile = "GEMINI.md"
		}
	}
	if contextFile != "" {
		if _, err := fs.Stat(fsys, strings.TrimPrefix(contextFile, "./")); err != nil {
			problems = append(problems, problem(contextFile, 0, contextFile+" is not in the extension folder.", "contextFileName names a Markdown file next to gemini-extension.json."))
		} else {
			manifest.Contributes.Prompts = append(manifest.Contributes.Prompts, PromptContribution{Slot: "agent.main", File: strings.TrimPrefix(contextFile, "./")})
		}
	}
	// skills/ is ordinary Agent Skills content. Spec §9 names mcpServers and
	// contextFileName; a SKILL.md is something Orb can run, so it is mapped too.
	manifest.Contributes.Skills = claudeSkills(fsys, nil)
	if presentJSON(dto.ExcludeTools) {
		problems = append(problems, problem(file, 0, "Orb does not apply Gemini excludeTools.", "A tool Orb should not call is a hook on tool.before, or leave it out of the connector."))
	}
	if presentJSON(dto.Settings) {
		problems = append(problems, problem(file, 0, "Orb does not import Gemini extension settings.", "Put user settings in the plugin's settings form."))
	}
	if presentJSON(dto.Plan) {
		problems = append(problems, problem(file, 0, "Orb does not use a Gemini plan directory.", "Remove plan."))
	}
	if presentJSON(dto.Themes) {
		problems = append(problems, problem(file, 0, "Orb does not apply a Gemini CLI theme.", "A look for the Orb is a themes entry with an accent."))
	}
	if hasEntries(fsys, "commands") {
		problems = append(problems, problem("commands", 0, "Orb does not run Gemini slash commands.", "Move the steps into a skill."))
	}
	if fileExists(fsys, "hooks/hooks.json") {
		problems = append(problems, problem("hooks/hooks.json", 0, "Orb does not run Gemini CLI hooks.", "A command hook in orb-plugin.json uses Orb's events, such as tool.before."))
	}
	if hasEntries(fsys, "agents") {
		problems = append(problems, problem("agents", 0, "Orb does not run Gemini sub-agents.", "A worker preset is an agents entry in orb-plugin.json."))
	}
	if hasEntries(fsys, "policies") {
		problems = append(problems, problem("policies", 0, "Orb does not run Gemini policy files.", "Hooks can narrow a tool call. They cannot widen one."))
	}
	return finishImport(manifest), problems
}

func importSkills(fsys fs.FS, files []string) (Manifest, []domain.PluginProblem) {
	sort.Strings(files)
	var problems []domain.PluginProblem
	var skills []SkillContribution
	var firstName, firstDesc string
	seen := map[string]bool{}
	for _, file := range files {
		data, err := fs.ReadFile(fsys, file)
		if err != nil {
			problems = append(problems, problem(file, 0, "Could not read "+file+".", "SKILL.md is the skill."))
			continue
		}
		text := strings.ReplaceAll(string(data), "\r\n", "\n")
		name := frontmatterName(text)
		if firstName == "" {
			firstName = name
			firstDesc = frontmatterValue(text, "description")
		}
		dir := path.Dir(file)
		if dir == "." || dir == "" {
			dir = "."
		}
		if seen[dir] {
			continue
		}
		seen[dir] = true
		skills = append(skills, SkillContribution{Path: dir})
	}
	id := slugID(firstName)
	if len(skills) > 1 {
		id = "imported-skills"
		problems = append(problems, problem("", 0, "This folder has several skills and no plugin name. Orb named it imported-skills.", "Add orb-plugin.json if the skills should keep their own ids."))
	}
	if id == "" {
		id = "imported-skill"
		problems = append(problems, problem("SKILL.md", 0, "The skill needs a name in its frontmatter. Orb named the plugin imported-skill.", "Set name to the folder name."))
	} else if len(skills) == 1 && firstName != "" && firstName != id {
		problems = append(problems, problem("SKILL.md", 0, "Orb named this plugin "+id+".", "Plugin ids use lowercase letters, digits, and dashes."))
	}
	description := strings.TrimSpace(firstDesc)
	if description == "" {
		description = "Imported skills."
	} else if utf8.RuneCountInString(description) > 120 {
		problems = append(problems, problem("SKILL.md", 0, "The skill description was shortened to 120 characters for the plugin.", "The skill file can keep the longer line. The plugin description is one sentence."))
		description = clip(description, 120)
	}
	name := id
	if len(skills) == 1 && firstName != "" {
		name = firstName
	}
	manifest := Manifest{
		Spec:        1,
		ID:          id,
		Name:        clip(name, 40),
		Version:     "0.0.0",
		Description: description,
		Contributes: Contributions{Skills: skills},
	}
	return finishImport(manifest), problems
}

func findSkillMarkdown(fsys fs.FS) []string {
	var out []string
	_ = fs.WalkDir(fsys, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", "node_modules", ".claude-plugin":
				if name != "." {
					return fs.SkipDir
				}
			}
			return nil
		}
		if entry.Name() == "SKILL.md" {
			out = append(out, name)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func finishImport(m Manifest) Manifest {
	m.Spec = 1
	if strings.TrimSpace(m.Version) == "" {
		m.Version = "0.0.0"
	}
	if strings.TrimSpace(m.Name) == "" {
		m.Name = m.ID
	}
	if strings.TrimSpace(m.Description) == "" {
		m.Description = "Imported plugin."
	}
	m.Name = clip(m.Name, 40)
	m.Description = clip(m.Description, 120)
	m.Author = clip(m.Author, 200)
	var perms []string
	for _, item := range Required(m) {
		perms = append(perms, FormatPermission(item))
	}
	m.Permissions = perms
	return m
}

func presentJSON(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	return len(raw) > 0 && string(raw) != "null" && string(raw) != "[]" && string(raw) != "{}"
}

func hasEntries(fsys fs.FS, dir string) bool {
	entries, err := fs.ReadDir(fsys, dir)
	return err == nil && len(entries) > 0
}

func fileExists(fsys fs.FS, name string) bool {
	info, err := fs.Stat(fsys, name)
	return err == nil && !info.IsDir()
}

func frontmatterValue(text, want string) string {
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
		if !ok || strings.TrimSpace(key) != want {
			continue
		}
		value = strings.TrimSpace(value)
		return strings.Trim(value, `"`)
	}
	return ""
}

func slugID(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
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
	if utf8.RuneCountInString(s) < 2 {
		return ""
	}
	if utf8.RuneCountInString(s) > 48 {
		s = string([]rune(s)[:48])
		s = strings.TrimRight(s, "-")
	}
	if !idPattern.MatchString(s) {
		return ""
	}
	return s
}

func clip(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}
