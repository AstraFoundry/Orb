package agent_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"orb.local/core/agent"
	"orb.local/core/gateway"
	"orb.local/core/goal"
	"orb.local/core/llm"
	"orb.local/core/task"
)

type fakeFolders struct{}

func (fakeFolders) List(context.Context, string, int) ([]agent.FolderEntry, error) {
	return []agent.FolderEntry{{Path: "/code/trip/art/mark.png", Size: 2048}}, nil
}

func (fakeFolders) ReadText(context.Context, string) (string, error) { return "# Tokyo trip", nil }

// The agent sees an unfiled goal with its folder, looks in it, and files
// the goal with the project, source and icon it found.
func TestAgentFilesAnUnfiledGoalFromWhatItSaw(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	book := goal.NewMemory()
	g, err := book.Open(ctx, "owner", "Compare flights", "Pick a flight.", "compare flights")
	if err != nil {
		t.Fatal(err)
	}
	book.SeeFolder(g.ID, "/code/trip")
	step := 0
	var tools []string
	model := modelFunc(func(_ context.Context, request llm.Request) (<-chan llm.Delta, error) {
		step++
		switch step {
		case 1:
			for _, tool := range request.Tools {
				tools = append(tools, tool.Name)
			}
			var snap map[string]any
			_ = json.Unmarshal([]byte(request.Messages[1].Content), &snap)
			if unfiled, _ := snap["unfiled_goals"].([]any); len(unfiled) != 1 {
				t.Fatalf("unfiled goals = %v", snap["unfiled_goals"])
			}
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{
				{ID: "l", Name: "look_in_folder", Arguments: `{"path":"/code/trip"}`},
				{ID: "r", Name: "read_text_file", Arguments: `{"path":"/code/trip/README.md"}`},
			}, Done: true}), nil
		case 2:
			last := request.Messages[len(request.Messages)-2].Content
			if !strings.Contains(last, "mark.png") {
				t.Fatalf("listing = %s", last)
			}
			return completion(llm.Delta{ToolCalls: []llm.ToolCall{
				{ID: "f", Name: "file_goal", Arguments: `{"goal_id":"` + string(g.ID) + `","project":"Tokyo trip","source":"/code/trip","icon":"/code/trip/art/mark.png","tags":["Travel"]}`},
			}, Done: true}), nil
		default:
			return completion(llm.Delta{Text: "Filed.", Done: true}), nil
		}
	})
	registry, err := gateway.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { registry.Close() })
	main, err := agent.New(agent.Config{Gateway: registry, Model: model, Goals: book, Folders: fakeFolders{}})
	if err != nil {
		t.Fatal(err)
	}
	manager, err := task.NewManager(ctx, task.Config{Gateway: registry, Worker: main.Run, Store: taskStore{}})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	submitAndWait(t, ctx, manager, "File my goals", task.Completed)
	for _, want := range []string{"file_goal", "merge_tags", "look_in_folder", "read_text_file"} {
		if !strings.Contains(strings.Join(tools, " "), want) {
			t.Fatalf("tools = %v, missing %s", tools, want)
		}
	}
	filed, err := book.Get(ctx, "owner", g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if filed.Project != "Tokyo trip" || len(filed.Tags) != 1 || filed.Tags[0] != "travel" {
		t.Fatalf("filed = %+v", filed)
	}
	// A later goal in the same folder joins the project without asking.
	next, _ := book.Open(ctx, "owner", "Book hotel", "Pick a hotel.", "hotel")
	book.SeeFolder(next.ID, "/code/trip")
	if got, _ := book.Get(ctx, "owner", next.ID); got.Project != "Tokyo trip" {
		t.Fatalf("next goal project = %q", got.Project)
	}
}
