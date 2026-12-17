package perception

import (
	"context"
	"testing"

	"orb.local/core/llm"
)

func TestLocateIsolatedPicture(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{`{"status":"located","box":[100,200,300,400]}`, "located"},
		{`{"status":"missing"}`, "missing"}, {`{"status":"ambiguous"}`, "ambiguous"},
		{`{"status":"located","box":[100,200,300,null]}`, ""},
		{`{"status":"located","box":[0,0,10,10,10]}`, ""},
		{`{"status":"missing","box":null}`, ""},
		{`{"status":"located","box":[0,0,10.5,10]}`, ""},
		{`{"status":"located","box":[0,0,10]}`, ""},
		{`{"status":"located","box":[10,0,10,10]}`, ""},
		{`{"status":"located","box":[-1,0,10,10]}`, ""},
		{`{"status":"located","box":[1,0,10,1001]}`, ""},
		{`{"status":"ambiguous","box":[0,0,1,1]}`, ""},
		{`{"status":"missing","status":"located","box":[0,0,1,1]}`, ""},
		{`{"status":"missing","op":"click"}`, ""},
		{"tool call", ""},
	} {
		m := modelFunc(func(_ context.Context, r llm.Request) (<-chan llm.Delta, error) {
			if len(r.Tools) != 0 || len(r.Messages) != 2 || len(r.Messages[1].Images) != 1 || string(r.Messages[1].Images[0]) != "picture" || r.Messages[1].Content != "tower" || r.WindowPreview != nil {
				t.Fatal("expected an isolated image request")
			}
			ch := make(chan llm.Delta, 1)
			d := llm.Delta{Done: true, Text: tc.raw}
			if tc.raw == "tool call" {
				d.ToolCalls = []llm.ToolCall{{Name: "computer_step"}}
				d.Text = `{"status":"missing"}`
			}
			ch <- d
			close(ch)
			return ch, nil
		})
		box, status, err := Locate(t.Context(), m, []byte("picture"), "tower")
		if status != tc.want || (err == nil) != (tc.want != "") || status == "located" && box != [4]int{100, 200, 300, 400} {
			t.Errorf("%s: %v %q %v", tc.raw, box, status, err)
		}
	}
}
