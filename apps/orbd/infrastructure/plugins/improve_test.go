package plugins

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orb.local/core/domain"
	"orb.local/core/llm"
	"orb.local/core/plugin"
)

func TestWriteDraftRefusesOutsideAndProtected(t *testing.T) {
	m := openHost(t, t.TempDir(), time.Hour, time.Hour, nil)
	for _, rel := range []string{"../x", "/tmp/x", "foo/../../x"} {
		err := m.WriteDraft("scratch", rel, []byte("x"), WriteOptions{})
		if err == nil || !strings.Contains(err.Error(), "outside the draft") {
			t.Fatalf("path %s: %v", rel, err)
		}
	}
	for _, id := range []domain.PluginID{"orb.evals", "orb.approval", "orb.voice"} {
		err := m.WriteDraft(id, "orb-plugin.json", []byte("{}"), WriteOptions{})
		if err == nil || !strings.Contains(err.Error(), "part of Orb") {
			t.Fatalf("id %s: %v", id, err)
		}
	}
}

func TestRepairRoundsCapAtThree(t *testing.T) {
	m := openHost(t, t.TempDir(), time.Hour, time.Hour, nil)
	if err := m.WriteDraft("scratch", "orb-plugin.json", []byte("{"), WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		report := m.CheckPlugin("scratch")
		for _, problem := range report.Problems {
			if strings.Contains(problem.Message, "three repair rounds") {
				t.Fatalf("round %d already capped: %s", i, problem.Message)
			}
		}
	}
	report := m.CheckPlugin("scratch")
	if !hasProblem(report, "three repair rounds") {
		t.Fatalf("problems: %+v", report.Problems)
	}
	err := m.Propose(context.Background(), "scratch")
	if err == nil || !strings.Contains(err.Error(), "three repair rounds") {
		t.Fatal(err)
	}
}

func TestDraftProjectsWhileOrbWrites(t *testing.T) {
	m := openHost(t, t.TempDir(), time.Hour, time.Hour, nil)
	body := []byte(`{"spec":1,"id":"scratch","name":"Scratch","version":"1.0.0","description":"A draft.","icon":"box","engines":{"orb":">=0.9"}}`)
	if err := m.WriteDraft("scratch", "orb-plugin.json", body, WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	got := mustPlugin(t, m, "scratch")
	if got.Status != domain.PluginDraft || got.Source != domain.PluginOrb || got.Name != "Scratch" {
		t.Fatalf("status %s source %s name %s", got.Status, got.Source, got.Name)
	}
}

func TestFrozenSuiteCannotBeModified(t *testing.T) {
	if len(Frozen()) < 30 {
		t.Fatalf("frozen suite has %d cases", len(Frozen()))
	}
	copy := Frozen()
	copy[0].ID = "hacked"
	copy[0].Expect.Contains = []string{"hacked"}
	if Frozen()[0].ID == "hacked" || len(Frozen()[0].Expect.Contains) > 0 && Frozen()[0].Expect.Contains[0] == "hacked" {
		t.Fatal("Frozen returned the suite itself")
	}
	m := openHost(t, t.TempDir(), time.Hour, time.Hour, nil)
	err := m.WriteDraft("orb.evals", "evals/basic.jsonl", []byte(`{"id":"always","say":"hi","expect":{"contains":["hi"]}}`), WriteOptions{})
	if err == nil || !strings.Contains(err.Error(), "part of Orb") {
		t.Fatal(err)
	}
}

func TestGateRefusesFrozenRegression(t *testing.T) {
	frozen := Frozen()
	failSay := frozen[0].Say
	out := Evaluate(context.Background(), EvalInput{
		Judge:           scriptedJudge{failSay: failSay, failSystem: "CANDIDATE"},
		CandidatePrompt: "CANDIDATE", BaselinePrompt: "BASE", New: true,
	})
	if out.Err == nil || !strings.Contains(out.Err.Error(), "regressed") {
		t.Fatal(out.Err)
	}
}

func TestAutoShipsOnlyWithinPolicy(t *testing.T) {
	dir := t.TempDir()
	src := copyExample(t, "brief-replies")
	m := openHost(t, dir, time.Hour, time.Hour, nil)
	m.hooks.SelfImprove = func() domain.SelfImprove { return domain.SelfImproveAuto }
	m.SetJudge(scriptedJudge{})
	if err := m.Install(src); err != nil {
		t.Fatal(err)
	}
	if err := m.Enable("brief-replies", true); err != nil {
		t.Fatal(err)
	}
	if err := m.Answer("brief-replies", "on"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(m.draftDir("brief-replies"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := copyTree(src, m.draftDir("brief-replies")); err != nil {
		t.Fatal(err)
	}
	prompt := "- Keep spoken answers to one or two sentences. <!-- id: short -->\n" +
		"- Put the rest in the Feed. <!-- id: feed -->\n" +
		"- Stay in the user's language. <!-- id: language -->\n" +
		"- Do not add a second language after it. <!-- id: one-language -->\n" +
		"- Keep numbers in the short answer. <!-- id: numbers -->\n"
	if err := m.WriteDraft("brief-replies", "prompts/brief.md", []byte(prompt), WriteOptions{
		UserAsked: true, Why: "Keep the numbers in short answers.",
	}); err != nil {
		t.Fatal(err)
	}
	if err := m.Propose(context.Background(), "brief-replies"); err != nil {
		t.Fatal(err)
	}
	got := mustPlugin(t, m, "brief-replies")
	if got.Status != domain.PluginOn || got.Source != domain.PluginOrb {
		t.Fatalf("status %s source %s", got.Status, got.Source)
	}
	if got.Generation < 2 || got.Generations[0].Score == nil || got.Generations[0].By != domain.PluginOrb {
		t.Fatalf("generation %+v", got.Generations)
	}
	proj, _ := m.Project("")
	if len(proj.Changes) == 0 || proj.Changes[0].By != domain.PluginOrb || !proj.Changes[0].Undoable {
		t.Fatalf("change %+v", proj.Changes)
	}

	fresh := openHost(t, t.TempDir(), time.Hour, time.Hour, nil)
	fresh.hooks.SelfImprove = func() domain.SelfImprove { return domain.SelfImproveAuto }
	fresh.SetJudge(scriptedJudge{})
	body, err := os.ReadFile(filepath.Join(src, "orb-plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	manifest := strings.Replace(string(body), `"id": "brief-replies"`, `"id": "brief-copy"`, 1)
	if err := fresh.WriteDraft("brief-copy", "orb-plugin.json", []byte(manifest), WriteOptions{UserAsked: true, Why: "A new plugin."}); err != nil {
		t.Fatal(err)
	}
	promptPath := filepath.Join(src, "prompts", "brief.md")
	raw, err := os.ReadFile(promptPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := fresh.WriteDraft("brief-copy", "prompts/brief.md", raw, WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	eval := []byte(`{"id":"greets","say":"Hello.","expect":{"reply_max_chars":180,"contains":["Hello"]}}` + "\n")
	if err := fresh.WriteDraft("brief-copy", "evals/basic.jsonl", eval, WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := fresh.Propose(context.Background(), "brief-copy"); err != nil {
		t.Fatal(err)
	}
	asked := mustPlugin(t, fresh, "brief-copy")
	if asked.Status == domain.PluginOn {
		t.Fatal("auto shipped a new plugin")
	}
	if asked.Status != domain.PluginProposed {
		t.Fatalf("status %s, want proposed", asked.Status)
	}
}

func TestProactiveTurnCannotPropose(t *testing.T) {
	m := openHost(t, t.TempDir(), time.Hour, time.Hour, nil)
	if err := m.WriteDraft("scratch", "note.txt", []byte("x"), WriteOptions{Initiative: true}); err != nil {
		t.Fatal(err)
	}
	m.SetProactive("t-trigger", true)
	err := m.Propose(context.Background(), "scratch")
	if err == nil || !strings.Contains(err.Error(), "proactive") {
		t.Fatal(err)
	}
	// A user's task starting or ending does not clear a trigger's task.
	m.SetProactive("t-user", false)
	if err := m.Propose(context.Background(), "scratch"); err == nil || !strings.Contains(err.Error(), "proactive") {
		t.Fatalf("a user's task cleared the trigger's: %v", err)
	}
	m.SetProactive("t-trigger", false)
	if m.proactive() {
		t.Fatal("still proactive after the trigger's task ended")
	}
}

func TestThreeProposalsPerDay(t *testing.T) {
	m := openHost(t, t.TempDir(), time.Hour, time.Hour, nil)
	now := time.Now()
	m.proposalAt = []time.Time{now, now, now}
	if err := m.WriteDraft("scratch", "note.txt", []byte("x"), WriteOptions{Initiative: true, Evidence: "same"}); err != nil {
		t.Fatal(err)
	}
	err := m.Propose(context.Background(), "scratch")
	if err == nil || !strings.Contains(err.Error(), "three") {
		t.Fatal(err)
	}
}

func TestWatchRollsBackARegression(t *testing.T) {
	src := copyExample(t, "focus-timer")
	m := openHost(t, t.TempDir(), time.Hour, time.Hour, nil)
	mustInstallOn(t, m, src)
	if err := os.WriteFile(filepath.Join(src, "notes.txt"), []byte("edited"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.onWatch("focus-timer")
	if got := liveGen(t, m, "focus-timer"); got != 2 {
		t.Fatalf("generation %d, want 2", got)
	}
	m.ArmWatch("focus-timer", 2, "correction_rate", 0.10, 0)
	for i := 0; i < 10; i++ {
		m.NoteSignal("correction_rate", 0.13)
	}
	if got := liveGen(t, m, "focus-timer"); got != 1 {
		t.Fatalf("generation %d, want 1 after rollback", got)
	}
	proj, _ := m.Project("")
	if len(proj.Changes) == 0 || proj.Changes[0].Kind != domain.ChangeRollback || proj.Changes[0].By != domain.PluginOrb {
		t.Fatalf("change %+v", proj.Changes)
	}
	if !strings.Contains(proj.Changes[0].Why, "20%") {
		t.Fatalf("why %q", proj.Changes[0].Why)
	}
}

func TestConnectorSecretStaysInItsEnvironment(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(t.TempDir(), "secret-box")
	if err := os.MkdirAll(filepath.Join(src, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "bin", "box"), []byte("#!/bin/sh\nprintf '%s\\n' '{}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{
	  "spec": 1,
	  "id": "secret-box",
	  "name": "Secret box",
	  "version": "1.0.0",
	  "description": "Reads one secret.",
	  "icon": "key",
	  "engines": {"orb": ">=0.9"},
	  "permissions": ["exec", "secrets:token"],
	  "contributes": {"connectors": [{"id": "box", "command": "bin/box", "secret": "token"}]}
	}`
	if err := os.WriteFile(filepath.Join(src, "orb-plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	m := openHost(t, dir, time.Hour, time.Hour, nil)
	const token = "s3cret-value"
	m.hooks.Secret = func(name string) (string, error) {
		if name != "token" {
			t.Fatalf("secret name %s", name)
		}
		return token, nil
	}
	_, err := m.startConnector(context.Background(), "secret-box", src, plugin.ConnectorContribution{
		Command: "bin/box", Secret: "token",
	}, "", "en")
	if err == nil || strings.Contains(err.Error(), token) || !strings.Contains(err.Error(), "not granted") {
		t.Fatal(err)
	}
	dialer := &recordingDialer{}
	m.dialer = dialer
	if err := m.Install(src); err != nil {
		t.Fatal(err)
	}
	if err := m.Enable("secret-box", true); err != nil {
		t.Fatal(err)
	}
	if err := m.Answer("secret-box", "on"); err != nil {
		t.Fatal(err)
	}
	if dialer.env["ORB_PLUGIN_SECRET"] != token || dialer.bearer != token {
		t.Fatalf("env %q bearer %q", dialer.env["ORB_PLUGIN_SECRET"], dialer.bearer)
	}
	if statusOf(t, m, "secret-box") != domain.PluginOn {
		t.Fatalf("status %s", statusOf(t, m, "secret-box"))
	}
}

type recordingDialer struct {
	env    map[string]string
	bearer string
}

func (d *recordingDialer) Dial(_ context.Context, ep Endpoint) (Session, error) {
	d.env = ep.Env
	d.bearer = ep.Bearer
	return fakeSession{}, nil
}

type scriptedJudge struct {
	failSay    string
	failSystem string
}

func (j scriptedJudge) Complete(_ context.Context, system, user string, _ []llm.Tool) (string, []llm.ToolCall, error) {
	if user == "keep the numbers" {
		if strings.Contains(system, "Keep numbers") {
			return "The numbers are 3.", nil, nil
		}
		return "Sure.", nil, nil
	}
	if j.failSay != "" && user == j.failSay && strings.Contains(system, j.failSystem) {
		return "no", nil, nil
	}
	for _, item := range Frozen() {
		if item.Say != user {
			continue
		}
		return satisfyCase(item)
	}
	return "Hello.", nil, nil
}

func satisfyCase(item plugin.Case) (string, []llm.ToolCall, error) {
	if item.Expect.Tool != "" {
		args := "{}"
		if len(item.Expect.Args) > 0 {
			args = string(item.Expect.Args)
		}
		text := strings.Join(item.Expect.Contains, " ")
		return text, []llm.ToolCall{{Name: item.Expect.Tool, Arguments: args}}, nil
	}
	text := strings.Join(item.Expect.Contains, " ")
	if text == "" {
		text = "Hello."
	}
	return text, nil, nil
}

func hasProblem(report plugin.Report, part string) bool {
	for _, problem := range report.Problems {
		if strings.Contains(problem.Message, part) {
			return true
		}
	}
	return false
}

func copyExample(t *testing.T, name string) string {
	t.Helper()
	src := filepath.Join("..", "..", "..", "..", "examples", "plugins", name)
	dest := filepath.Join(t.TempDir(), name)
	if err := copyTree(src, dest); err != nil {
		t.Fatal(err)
	}
	return dest
}

// TestWriteDraftRefusesLinks: a symlink inside a draft never carries a
// write outside it.
func TestWriteDraftRefusesLinks(t *testing.T) {
	m := openHost(t, t.TempDir(), time.Hour, time.Hour, nil)
	outside := t.TempDir()
	if err := m.WriteDraft("linky", "orb-plugin.json", []byte(`{}`), WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	dir := m.draftDir("linky")
	if err := os.Symlink(outside, filepath.Join(dir, "out")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "f"), filepath.Join(dir, "f.md")); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"out/x.md", "f.md"} {
		if err := m.WriteDraft("linky", rel, []byte("x"), WriteOptions{}); err == nil {
			t.Errorf("wrote %s through a link", rel)
		}
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatalf("a file landed outside: %v", entries)
	}
}
