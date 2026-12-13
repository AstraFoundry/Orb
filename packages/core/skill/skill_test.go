package skill

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSeedDocumentHoldsHarnessSubmodule(t *testing.T) {
	doc := Document()
	if !strings.Contains(doc, "Submodule: "+Submodule) || !strings.Contains(doc, SubmoduleTitle) {
		t.Fatal("skill document does not contain the harness-learning submodule")
	}
	if !strings.Contains(doc, "manage_skill") || !strings.Contains(doc, "list_skills") || !strings.Contains(doc, "view_skill") {
		t.Fatal("skill document does not name the manage and disclosure operations")
	}
	if !strings.Contains(doc, "Do not scan other agents") {
		t.Fatal("skill document does not keep the borrow path")
	}
	if err := checkNewDocument(Name, doc); err != nil {
		t.Fatal(err)
	}
	fm, _, err := splitFront(doc)
	if err != nil {
		t.Fatal(err)
	}
	if utf8.RuneCountInString(fm["description"]) > indexDescription {
		t.Fatalf("description width = %d", utf8.RuneCountInString(fm["description"]))
	}
}

func TestFirstStartNamesSkillWithoutBody(t *testing.T) {
	prompt := FirstStartPrompt()
	if !strings.Contains(prompt, Name) || !strings.Contains(strings.ToLower(prompt), "load") {
		t.Fatalf("prompt = %q", prompt)
	}
	if strings.Contains(prompt, "Submodule: "+Submodule) {
		t.Fatal("first-start prompt included the skill body")
	}
}

func TestNoteStartPinsLaterWithoutBody(t *testing.T) {
	root := t.TempDir()
	first, err := NoteStart(root)
	if err != nil {
		t.Fatal(err)
	}
	if first != FirstStartPrompt() {
		t.Fatalf("first = %q", first)
	}
	body, err := os.ReadFile(filepath.Join(root, Category, Name, "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != Document() {
		t.Fatal("seed skill was not written")
	}
	later, err := NoteStart(root)
	if err != nil {
		t.Fatal(err)
	}
	if later != PinPrompt([]string{Name}) {
		t.Fatalf("later = %q", later)
	}
	if strings.Contains(later, "Submodule: "+Submodule) {
		t.Fatal("later start dumped the skill body")
	}

	// An existing auto_load list wins over the default pin.
	pinned := t.TempDir()
	if err := os.WriteFile(filepath.Join(pinned, "autoload.json"), []byte("{\"introduced\":true,\"auto_load\":[\"make-tea\"]}"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := NoteStart(pinned)
	if err != nil {
		t.Fatal(err)
	}
	if got != PinPrompt([]string{"make-tea"}) {
		t.Fatalf("pinned = %q", got)
	}
}

func TestProgressiveDisclosureAndManage(t *testing.T) {
	root := t.TempDir()
	if err := Ensure(root); err != nil {
		t.Fatal(err)
	}
	lib := Library{Root: root}
	names, err := lib.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 || names[0] != Name {
		t.Fatalf("names = %#v", names)
	}
	view, err := lib.View(Name)
	if err != nil || !strings.Contains(view, SubmoduleTitle) {
		t.Fatalf("view = %q err=%v", view, err)
	}
	file, err := lib.ViewFile(Name, "references/"+Submodule+".md")
	if err != nil || !strings.Contains(file, SubmoduleTitle) {
		t.Fatalf("file = %q err=%v", file, err)
	}
	if _, err := lib.ViewFile(Name, "../autoload.json"); err == nil {
		t.Fatal("view escaped the skill directory")
	}

	created := `---
name: make-tea
description: Brew tea the same way each time.
---

# Make tea

Boil water, then steep.
`
	if err := lib.Manage(Request{Action: Create, Category: "kitchen", Name: "make-tea", New: created}); err != nil {
		t.Fatal(err)
	}
	wide := strings.Replace(created, "Brew tea the same way each time.", strings.Repeat("a", indexDescription+1), 1)
	if err := lib.Manage(Request{Action: Create, Category: "kitchen", Name: "too-wide", New: wide}); err == nil {
		t.Fatal("expected the index cap to reject a new description")
	}
	names, err = lib.List()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(names, ",") != "make-tea,"+Name {
		t.Fatalf("names = %#v", names)
	}
	if err := lib.Manage(Request{Action: Create, Name: "make-tea", Category: "kitchen", File: "references/water.md", New: "Use fresh water.\n"}); err != nil {
		t.Fatal(err)
	}
	if err := lib.Manage(Request{Action: Patch, Name: "make-tea", Old: "steep", New: "steep four minutes"}); err != nil {
		t.Fatal(err)
	}
	patched, err := lib.View("make-tea")
	if err != nil || !strings.Contains(patched, "steep four minutes") {
		t.Fatalf("patched = %q err=%v", patched, err)
	}
	if err := lib.Manage(Request{Action: Delete, Name: "make-tea", File: "references/water.md"}); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.ViewFile("make-tea", "references/water.md"); err == nil {
		t.Fatal("deleted file is still visible")
	}
	if err := lib.Manage(Request{Action: Delete, Name: "make-tea"}); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.View("make-tea"); err == nil {
		t.Fatal("deleted skill is still visible")
	}
	if err := CheckDocument("make-tea", "---\nname: make-tea\ndescription: Boil water and steep tea.\n---\nBoil, then steep.\n"); err != nil {
		t.Fatal(err)
	}
	if err := CheckDocument("make-tea", "---\nname: other\ndescription: Boil water and steep tea.\n---\nBoil.\n"); err == nil {
		t.Fatal("mismatched skill name")
	}
	names, err = lib.List()
	if err != nil || len(names) != 1 || names[0] != Name {
		t.Fatalf("names = %#v err=%v", names, err)
	}
}
