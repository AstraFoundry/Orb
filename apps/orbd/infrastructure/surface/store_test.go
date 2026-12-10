package surface

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"orb.local/core/domain"
	contract "orb.local/core/surface"
)

const goalXML = `<goal status="active"><headline id="headline">Goal</headline><section id="scope"><p id="detail">Original</p></section></goal>`
const postXML = `<post topic="checks" goal="goal-a" kind="deliverable" rank="quiet"><headline id="headline">Checks</headline><ask id="next"><option value="review">Review</option><option value="wait">Wait</option></ask></post>`

func testStore(t *testing.T, dir string, opts StoreOptions) *Store {
	t.Helper()
	store, err := NewStore(dir, opts)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func create(t *testing.T, store *Store, target Target, source string) contract.Document {
	t.Helper()
	doc, err := store.CreateDocument(target, []byte(source))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestStoreIsolation(t *testing.T) {
	data := t.TempDir()
	store := testStore(t, data, StoreOptions{})
	target := Target{Kind: contract.Goal, ID: "goal-a"}
	create(t, store, target, goalXML)
	if err := store.SetGoalSessions("goal-a", GoalSessions{SessionIDs: []domain.SessionID{"real"}}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetGoalWorktree("goal-a", GoalWorktree{Path: "/checkout", Branch: "goal-a"}); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(data, "goals", "goal-a")
	serverOwned := filepath.Join(root, ".state", "sessions.json")
	before, err := os.ReadFile(serverOwned)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../.state", filepath.Join(root, "assets", "alias")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".state/sessions.json", "assets/../.state/sessions.json", "assets/%2e%2e/.state/sessions.json", "assets/alias/sessions.json"} {
		if err := store.WriteAsset(target, name, []byte("forged")); !errors.Is(err, contract.ErrInvalid) {
			t.Errorf("write %q: %v", name, err)
		}
		if _, err := store.ReadAsset(target, name); !errors.Is(err, contract.ErrInvalid) {
			t.Errorf("read %q: %v", name, err)
		}
	}
	if _, err := store.Detail(Target{Kind: contract.Post, ID: "../goals/goal-a"}); !errors.Is(err, contract.ErrInvalid) {
		t.Fatalf("target traversal: %v", err)
	}
	if err := os.Symlink(root, filepath.Join(data, "goals", "linked")); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Detail(Target{Kind: contract.Goal, ID: "linked"}); !errors.Is(err, contract.ErrInvalid) {
		t.Fatalf("target symlink: %v", err)
	}
	after, err := os.ReadFile(serverOwned)
	if err != nil || string(before) != string(after) {
		t.Fatalf("changed server-owned state: %s %v", after, err)
	}
	detail, err := store.Detail(target)
	if err != nil || detail.Sessions == nil || detail.Sessions.SessionIDs[0] != "real" || detail.Worktree.Branch != "goal-a" {
		t.Fatalf("runtime state: %+v, %v", detail, err)
	}
}

func TestStoreRequiresRealEvidenceAndAssets(t *testing.T) {
	store := testStore(t, t.TempDir(), StoreOptions{EvidenceExists: func(ref domain.EvidenceRef) bool {
		return ref.SessionID == "real" && ref.EntryEnd <= 4
	}})
	target := Target{Kind: contract.Post, ID: "post-a"}
	bad := `<post><headline>Checks</headline><evidence session="fake" seq="1"/><img src="assets/missing.png"/></post>`
	var invalid *CheckError
	if _, err := store.CreateDocument(target, []byte(bad)); !errors.As(err, &invalid) || len(invalid.Issues) != 2 {
		t.Fatalf("expected orb-check errors: %+v", err)
	}
	if _, err := store.Detail(target); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("invalid document became visible: %v", err)
	}
	if err := store.WriteAsset(target, "assets/widget.html", []byte("<script src='external.js'></script>")); !errors.Is(err, contract.ErrInvalid) {
		t.Fatalf("unsafe HTML accepted: %v", err)
	}
	if err := store.WriteAsset(target, "assets/widget.html", []byte("<p>Measurements</p>")); err != nil {
		t.Fatal(err)
	}
	create(t, store, target, `<post><headline>Checks</headline><evidence session="real" seq="1-4"/><dynamic src="assets/widget.html"/></post>`)
}

func TestSoftDeleteHidesUntilRestored(t *testing.T) {
	store := testStore(t, t.TempDir(), StoreOptions{})
	post := Target{Kind: contract.Post, ID: "post-a"}
	goal := Target{Kind: contract.Goal, ID: "goal-a"}
	create(t, store, post, postXML)
	create(t, store, goal, goalXML)
	if err := store.SetPostDelivery(domain.PostID("post-a"), PostDelivery{Pinned: true}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetDeleted(post, true); err != nil {
		t.Fatal(err)
	}
	if err := store.SetDeleted(goal, true); err != nil {
		t.Fatal(err)
	}
	posts, err := store.List(contract.Post)
	if err != nil || len(posts) != 0 {
		t.Fatalf("deleted post still listed: %+v %v", posts, err)
	}
	goals, err := store.List(contract.Goal)
	if err != nil || len(goals) != 0 {
		t.Fatalf("deleted goal still listed: %+v %v", goals, err)
	}
	detail, err := store.Detail(post)
	if err != nil || detail.Delivery == nil || detail.Delivery.DeletedAt.IsZero() || !detail.Delivery.Pinned {
		t.Fatalf("delete dropped the post or its pin: %+v %v", detail.Delivery, err)
	}
	if err := store.SetDeleted(post, false); err != nil {
		t.Fatal(err)
	}
	if err := store.SetDeleted(goal, false); err != nil {
		t.Fatal(err)
	}
	posts, err = store.List(contract.Post)
	if err != nil || len(posts) != 1 || posts[0].ID != "post-a" {
		t.Fatalf("restored post: %+v %v", posts, err)
	}
	detail, err = store.Detail(post)
	if err != nil || detail.Delivery == nil || !detail.Delivery.DeletedAt.IsZero() || !detail.Delivery.Pinned {
		t.Fatalf("restore dropped the pin: %+v %v", detail.Delivery, err)
	}
	goals, err = store.List(contract.Goal)
	if err != nil || len(goals) != 1 || goals[0].ID != "goal-a" {
		t.Fatalf("restored goal: %+v %v", goals, err)
	}
}

func TestGoalSaveDoesNotResurrectSoftDelete(t *testing.T) {
	dir := t.TempDir()
	store := testStore(t, dir, StoreOptions{})
	goal := Target{Kind: contract.Goal, ID: "goal-a"}
	post := Target{Kind: contract.Post, ID: "post-a"}
	create(t, store, goal, goalXML)
	create(t, store, post, postXML)
	if err := store.SetDeleted(goal, true); err != nil {
		t.Fatal(err)
	}
	if err := store.SetDeleted(post, true); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.loadGoal("goal-a")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.saveGoals(loaded.goalOwner, []domain.Goal{loaded.Goal}); err != nil {
		t.Fatal(err)
	}
	goals, err := store.List(contract.Goal)
	if err != nil || len(goals) != 0 {
		t.Fatalf("goal save listed a deleted goal: %+v %v", goals, err)
	}
	reopened := testStore(t, dir, StoreOptions{})
	goals, err = reopened.List(contract.Goal)
	if err != nil || len(goals) != 0 {
		t.Fatalf("reopen listed a deleted goal: %+v %v", goals, err)
	}
	posts, err := reopened.List(contract.Post)
	if err != nil || len(posts) != 0 {
		t.Fatalf("reopen listed a deleted post: %+v %v", posts, err)
	}
	if err := reopened.SetDeleted(goal, false); err != nil {
		t.Fatal(err)
	}
	if err := reopened.SetDeleted(post, false); err != nil {
		t.Fatal(err)
	}
	goals, err = reopened.List(contract.Goal)
	if err != nil || len(goals) != 1 || goals[0].ID != "goal-a" {
		t.Fatalf("restored goal after reopen: %+v %v", goals, err)
	}
	posts, err = reopened.List(contract.Post)
	if err != nil || len(posts) != 1 || posts[0].ID != "post-a" {
		t.Fatalf("restored post after reopen: %+v %v", posts, err)
	}
}

func TestConcurrentPatchesCommitDisjointChanges(t *testing.T) {
	store := testStore(t, t.TempDir(), StoreOptions{})
	target := Target{Kind: contract.Goal, ID: "goal-a"}
	doc := create(t, store, target, goalXML)
	var workers sync.WaitGroup
	for id, replacement := range map[string]string{
		"headline": "<headline>User title</headline>",
		"detail":   "<p>Agent detail</p>",
	} {
		block, _ := doc.Block(id)
		workers.Go(func() {
			_, err := store.PatchDocument(target, []contract.BlockPatch{{ID: id, Revision: block.Revision(), XML: replacement}})
			if err != nil {
				t.Error(err)
			}
		})
	}
	workers.Wait()
	got, err := store.Detail(target)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := got.Document.Block("detail")
	if got.Headline != "User title" || block.Text != "Agent detail" {
		t.Fatalf("lost concurrent edit: %+v; detail=%+v", got, block)
	}
}

func TestArchiveKeepsGoalAndHidesPost(t *testing.T) {
	dir := t.TempDir()
	store := testStore(t, dir, StoreOptions{})
	post := Target{Kind: contract.Post, ID: "post-a"}
	goal := Target{Kind: contract.Goal, ID: "goal-a"}
	create(t, store, post, postXML)
	create(t, store, goal, goalXML)
	running := domain.Goal{ID: "goal-a", Title: "Goal", Tasks: []domain.GoalTask{{ID: "t1", GoalID: "goal-a", Title: "Run", Status: domain.GoalTaskRunning}}}
	if err := store.saveGoals("", []domain.Goal{running}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetArchived(post, true); err != nil {
		t.Fatal(err)
	}
	if err := store.SetArchived(goal, true); err != nil {
		t.Fatal(err)
	}
	if posts, err := store.List(contract.Post); err != nil || len(posts) != 0 {
		t.Fatalf("archived post still listed: %+v %v", posts, err)
	}
	if d, err := store.Detail(post); err != nil || d.Delivery == nil || d.Delivery.ArchivedAt.IsZero() {
		t.Fatalf("archived post detail: %+v %v", d.Delivery, err)
	}
	// A goal save rebuilds tasks.json; the archive outlives it and a reopen.
	loaded, err := store.loadGoal("goal-a")
	if err != nil || loaded.Status != domain.GoalArchived {
		t.Fatalf("loaded archived goal: %+v %v", loaded.Goal, err)
	}
	if err := store.saveGoals(loaded.goalOwner, []domain.Goal{loaded.Goal}); err != nil {
		t.Fatal(err)
	}
	reopened := testStore(t, dir, StoreOptions{})
	goals, err := reopened.List(contract.Goal)
	if err != nil || len(goals) != 1 || goals[0].Status != domain.GoalArchived {
		t.Fatalf("archived goal after save and reopen: %+v %v", goals, err)
	}
	if err := reopened.SetArchived(goal, false); err != nil {
		t.Fatal(err)
	}
	if err := reopened.SetArchived(post, false); err != nil {
		t.Fatal(err)
	}
	goals, err = reopened.List(contract.Goal)
	if err != nil || len(goals) != 1 || goals[0].Status != domain.GoalActive {
		t.Fatalf("unarchived goal: %+v %v", goals, err)
	}
	if posts, err := reopened.List(contract.Post); err != nil || len(posts) != 1 {
		t.Fatalf("unarchived post: %+v %v", posts, err)
	}
}
