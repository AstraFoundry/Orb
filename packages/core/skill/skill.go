package skill

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	// Name is the self-evolving skill the first start tells the agent to load.
	Name = "self-evolving"
	// Category groups Orb's own procedures.
	Category = "evolve"
	// Submodule is the harness-learning chapter inside Name.
	Submodule = "learn-harnesses"
	// SubmoduleTitle is the harness-learning procedure.
	SubmoduleTitle = "Learn connectors, skills, and instruction config from other harnesses"

	maxName          = 64
	maxDescription   = 1024
	indexDescription = 60
	maxBody          = 100_000
)

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// Document is the seed SKILL.md, including the learn-harnesses submodule.
func Document() string { return seedDocument }

// FirstStartPrompt tells the agent to load the skill. It names the skill and
// does not include the skill body.
func FirstStartPrompt() string {
	return "Load the self-evolving skill with view_skill. It is how you learn connectors, skills, and instruction config from other harnesses. list_skills returns names only. Do not paste the skill body into later turns."
}

// PinPrompt is the later-start pin. names come from skills.auto_load. An
// empty list pins only this skill. The text names skills and omits their bodies.
func PinPrompt(names []string) string {
	if len(names) == 0 {
		names = []string{Name}
	}
	return "Pinned skills: " + strings.Join(names, ", ") + ". View a skill by name with view_skill when you need it. Do not paste skill bodies into later turns."
}

const seedDocument = `---
name: self-evolving
description: Update Orb skills and learn other harnesses.
---

# Self-evolving

This skill is procedural memory. Standing facts stay in memory. list_skills returns names only. view_skill returns one skill, or one file inside it when you pass a file path. Do not carry every skill body in the prompt.

manage_skill creates a skill, patches a skill and its files, and deletes a skill or one of its files. Patch an existing skill before you create one. Do not save a broken tool, a one-off story, or a failed attempt as a workflow.

## Submodule: learn-harnesses

Learn connectors, skills, and instruction config from other harnesses.

Inspect what the inherit offer and the borrow scan already found. Do not scan other agents' home directories yourself. The offer lists connectors, skills, and instructions. Bring an item in only when the user accepts that offer. Not now leaves it. Borrowed skills stay mounted. Instructions are appended where the user does not manage them as facts. A connector is Orb's own after it is taken over.

The same procedure is in references/learn-harnesses.md. View that file when you need the steps alone.
`

const referenceDocument = `# learn-harnesses

Learn connectors, skills, and instruction config from other harnesses.

1. Read the inheritance offer. It names the connectors, skills, and instructions the borrow scan already found.
2. Do not start a second scan of other harness homes.
3. When the user brings the offer over, borrow those ids through the existing borrow path. When the user says not now, leave them declined.
4. Mounted skills stay where they are. Do not copy them into this directory.
5. If this procedure is wrong, patch this skill with manage_skill. Do not create a second skill for the same job.
`

type pinFile struct {
	Introduced bool     `json:"introduced"`
	AutoLoad   []string `json:"auto_load,omitempty"`
}

// Ensure writes the seed skill when its SKILL.md is absent. An existing
// SKILL.md is left in place so a later patch survives the next start.
func Ensure(root string) error {
	dir := filepath.Join(root, Category, Name)
	if err := os.MkdirAll(filepath.Join(dir, "references"), 0o700); err != nil {
		return fmt.Errorf("skill: %w", err)
	}
	if err := writeIfMissing(filepath.Join(dir, "SKILL.md"), Document()); err != nil {
		return err
	}
	return writeIfMissing(filepath.Join(dir, "references", Submodule+".md"), referenceDocument)
}

// NoteStart prepares the skills directory and returns the prompt for this
// start. The first call tells the agent to load the skill. Later calls pin
// skills.auto_load when that list is already set, and otherwise pin only
// this skill. Neither prompt includes the skill body.
func NoteStart(root string) (string, error) {
	if err := Ensure(root); err != nil {
		return "", err
	}
	path := filepath.Join(root, "autoload.json")
	cur, err := readPins(path)
	if err != nil {
		return "", err
	}
	if !cur.Introduced {
		cur.Introduced = true
		if len(cur.AutoLoad) == 0 {
			cur.AutoLoad = []string{Name}
		}
		if err := writePins(path, cur); err != nil {
			return "", err
		}
		return FirstStartPrompt(), nil
	}
	return PinPrompt(cur.AutoLoad), nil
}

func writeIfMissing(path, body string) error {
	_, err := os.Stat(path)
	if err == nil {
		return nil
	}
	if !os.IsNotExist(err) {
		return fmt.Errorf("skill: %w", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		return fmt.Errorf("skill: %w", err)
	}
	return nil
}

func readPins(path string) (pinFile, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return pinFile{}, nil
	}
	if err != nil {
		return pinFile{}, fmt.Errorf("skill: %w", err)
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return pinFile{}, nil
	}
	var cur pinFile
	if err := json.Unmarshal(b, &cur); err != nil {
		return pinFile{}, fmt.Errorf("skill: autoload: %w", err)
	}
	return cur, nil
}

func writePins(path string, cur pinFile) error {
	b, err := json.MarshalIndent(cur, "", "  ")
	if err != nil {
		return fmt.Errorf("skill: %w", err)
	}
	b = append(b, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("skill: %w", err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return fmt.Errorf("skill: %w", err)
	}
	return nil
}

// Action is one manage operation.
type Action string

const (
	Create Action = "create"
	Patch  Action = "patch"
	Delete Action = "delete"
)

// Request is one manage call. File empty means the skill itself.
// Patch replaces Old with New inside that file. Old must match once.
type Request struct {
	Action   Action
	Category string
	Name     string
	File     string
	Old      string
	New      string
}

// Library reads and revises skills under Root.
type Library struct {
	Root string
}

// List returns skill names only, in order.
func (l Library) List() ([]string, error) {
	entries, err := os.ReadDir(l.Root)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("skill: %w", err)
	}
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		kids, err := os.ReadDir(filepath.Join(l.Root, entry.Name()))
		if err != nil {
			return nil, fmt.Errorf("skill: %w", err)
		}
		for _, kid := range kids {
			if !kid.IsDir() {
				continue
			}
			_, err := os.Stat(filepath.Join(l.Root, entry.Name(), kid.Name(), "SKILL.md"))
			if err == nil {
				names = append(names, kid.Name())
			}
		}
	}
	sort.Strings(names)
	return names, nil
}

// View returns one skill's SKILL.md.
func (l Library) View(name string) (string, error) {
	dir, err := l.Dir(name)
	if err != nil {
		return "", err
	}
	return readBounded(filepath.Join(dir, "SKILL.md"))
}

// ViewFile returns one file inside a skill.
func (l Library) ViewFile(name, file string) (string, error) {
	dir, err := l.Dir(name)
	if err != nil {
		return "", err
	}
	path, err := inside(dir, file)
	if err != nil {
		return "", err
	}
	return readBounded(path)
}

// Dir is the directory of the one skill named name.
func (l Library) Dir(name string) (string, error) {
	if err := validName(name); err != nil {
		return "", err
	}
	entries, err := os.ReadDir(l.Root)
	if os.IsNotExist(err) {
		return "", fmt.Errorf("skill: %s is not a skill", name)
	}
	if err != nil {
		return "", fmt.Errorf("skill: %w", err)
	}
	var found string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(l.Root, entry.Name(), name)
		_, err := os.Stat(filepath.Join(dir, "SKILL.md"))
		if err != nil {
			continue
		}
		if found != "" {
			return "", fmt.Errorf("skill: more than one %s", name)
		}
		found = dir
	}
	if found == "" {
		return "", fmt.Errorf("skill: %s is not a skill", name)
	}
	return found, nil
}

// Manage creates, patches, or deletes a skill or one of its files.
func (l Library) Manage(req Request) error {
	switch req.Action {
	case Create:
		return l.create(req)
	case Patch:
		return l.patch(req)
	case Delete:
		return l.remove(req)
	default:
		return fmt.Errorf("skill: unknown action %q", req.Action)
	}
}

func (l Library) create(req Request) error {
	category := req.Category
	if strings.TrimSpace(category) == "" {
		category = Category
	}
	if err := validName(category); err != nil {
		return err
	}
	if err := validName(req.Name); err != nil {
		return err
	}
	dir := filepath.Join(l.Root, category, req.Name)
	rel := strings.TrimSpace(req.File)
	if rel == "" || rel == "SKILL.md" {
		if _, err := os.Stat(filepath.Join(dir, "SKILL.md")); err == nil {
			return fmt.Errorf("skill: %s already exists", req.Name)
		}
		if err := checkNewDocument(req.Name, req.New); err != nil {
			return err
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("skill: %w", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(req.New), 0o644); err != nil {
			return fmt.Errorf("skill: %w", err)
		}
		return nil
	}
	if _, err := os.Stat(filepath.Join(dir, "SKILL.md")); err != nil {
		return fmt.Errorf("skill: create %s before adding a file", req.Name)
	}
	path, err := inside(dir, rel)
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("skill: %s already exists", rel)
	}
	if strings.TrimSpace(req.New) == "" {
		return fmt.Errorf("skill: file is empty")
	}
	if utf8.RuneCountInString(req.New) > maxBody {
		return fmt.Errorf("skill: file is too long")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("skill: %w", err)
	}
	if err := os.WriteFile(path, []byte(req.New), 0o644); err != nil {
		return fmt.Errorf("skill: %w", err)
	}
	return nil
}

func (l Library) patch(req Request) error {
	dir, err := l.Dir(req.Name)
	if err != nil {
		return err
	}
	path, err := inside(dir, req.File)
	if err != nil {
		return err
	}
	if strings.TrimSpace(req.Old) == "" {
		return fmt.Errorf("skill: patch text is empty")
	}
	text, err := readBounded(path)
	if err != nil {
		return err
	}
	if strings.Count(text, req.Old) != 1 {
		return fmt.Errorf("skill: patch text must match once")
	}
	next := strings.Replace(text, req.Old, req.New, 1)
	if filepath.Base(path) == "SKILL.md" {
		if err := checkDocument(req.Name, next, false); err != nil {
			return err
		}
	} else if utf8.RuneCountInString(next) > maxBody {
		return fmt.Errorf("skill: file is too long")
	}
	if err := os.WriteFile(path, []byte(next), 0o644); err != nil {
		return fmt.Errorf("skill: %w", err)
	}
	return nil
}

func (l Library) remove(req Request) error {
	dir, err := l.Dir(req.Name)
	if err != nil {
		return err
	}
	if strings.TrimSpace(req.File) == "" || req.File == "SKILL.md" {
		if err := os.RemoveAll(dir); err != nil {
			return fmt.Errorf("skill: %w", err)
		}
		return nil
	}
	path, err := inside(dir, req.File)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("skill: %w", err)
	}
	return nil
}

// CheckDocument checks a SKILL.md the way a new skill is admitted.
// name must match the frontmatter, the description is at most 60
// characters, and the body is present and at most 100,000 characters.
func CheckDocument(name, text string) error {
	if err := validName(name); err != nil {
		return err
	}
	return checkDocument(name, text, true)
}

func checkNewDocument(name, text string) error {
	return checkDocument(name, text, true)
}

func checkDocument(name, text string, indexCap bool) error {
	fm, body, err := splitFront(text)
	if err != nil {
		return err
	}
	if fm["name"] != name {
		return fmt.Errorf("skill: frontmatter name must be %s", name)
	}
	desc := fm["description"]
	if strings.TrimSpace(desc) == "" {
		return fmt.Errorf("skill: description is empty")
	}
	if utf8.RuneCountInString(desc) > maxDescription {
		return fmt.Errorf("skill: description is too long")
	}
	if indexCap && utf8.RuneCountInString(desc) > indexDescription {
		return fmt.Errorf("skill: description is wider than the index")
	}
	if strings.TrimSpace(body) == "" {
		return fmt.Errorf("skill: body is empty")
	}
	if utf8.RuneCountInString(body) > maxBody {
		return fmt.Errorf("skill: body is too long")
	}
	return nil
}

func validName(name string) error {
	if name == "" || utf8.RuneCountInString(name) > maxName || !namePattern.MatchString(name) {
		return fmt.Errorf("skill: name %q is not a skill name", name)
	}
	return nil
}

func inside(dir, rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" {
		rel = "SKILL.md"
	}
	if filepath.IsAbs(rel) {
		return "", fmt.Errorf("skill: file must stay inside the skill")
	}
	clean := filepath.Clean(filepath.Join(dir, rel))
	got, err := filepath.Rel(dir, clean)
	if err != nil || got == ".." || strings.HasPrefix(got, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("skill: file must stay inside the skill")
	}
	return clean, nil
}

func readBounded(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("skill: %w", err)
	}
	if utf8.RuneCount(b) > maxBody {
		return "", fmt.Errorf("skill: file is too long")
	}
	return string(b), nil
}

func splitFront(text string) (map[string]string, string, error) {
	if !strings.HasPrefix(text, "---\n") {
		return nil, "", fmt.Errorf("skill: SKILL.md must start with frontmatter")
	}
	rest := strings.TrimPrefix(text, "---\n")
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return nil, "", fmt.Errorf("skill: SKILL.md frontmatter is incomplete")
	}
	block := rest[:end]
	body := strings.TrimPrefix(rest[end+len("\n---"):], "\n")
	out := map[string]string{}
	for _, line := range strings.Split(block, "\n") {
		key, value, ok := strings.Cut(strings.TrimRight(line, "\r"), ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key == "" {
			continue
		}
		if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
			value = value[1 : len(value)-1]
		}
		out[key] = value
	}
	return out, body, nil
}
