package runtime

import (
	"context"
	"path/filepath"
	"testing"

	"orb.local/core/task"
)

func TestTaskJournalUpsertsByID(t *testing.T) {
	j := &taskJournal{journal[task.ID, task.Task]{
		path: filepath.Join(t.TempDir(), "tasks.json"),
		key:  func(item task.Task) task.ID { return item.ID },
	}}
	ctx := context.Background()
	for _, item := range []task.Task{{ID: "a", Objective: "one"}, {ID: "a", Objective: "two"}, {ID: "b", Objective: "three"}} {
		if err := j.SaveTask(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	got, err := j.LoadTasks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "a" || got[0].Objective != "two" || got[1].ID != "b" {
		t.Fatalf("%+v", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := j.SaveTask(ctx, task.Task{ID: "c"}); err == nil {
		t.Fatal("wrote a task after cancellation")
	}
}
