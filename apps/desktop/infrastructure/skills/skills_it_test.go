package skills

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestLearnHackerNews(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" {
		t.Skip("set ORB_IT=1 to author a skill with cursor-agent")
	}
	if _, err := exec.LookPath("cursor-agent"); err != nil {
		t.Skip("cursor-agent is not on PATH")
	}
	dir := t.TempDir()
	svc := &Service{
		DataDir: dir,
		Author: func(ctx context.Context, instructions, skillDir string) error {
			prompt := instructions + `

Task: implement this skill now.
Set kind to "cli". Keep the existing id. Name it "Hacker News".
Command name "top", description "Top stories", arg "limit".
template must be "node top.js {limit}" and script must be "top.js".
top.js uses Node fetch against https://hacker-news.firebaseio.com/v0/topstories.json and https://hacker-news.firebaseio.com/v0/item/<id>.json.
Print one story title per line, up to limit (default 5). No other text.
If process.argv includes --check, print {"ok":true} and exit 0 without using the network.
Do not create or edit files outside this directory. Do not ask questions.`
			cmd := exec.CommandContext(ctx, "cursor-agent",
				"-p", "--force", "--trust",
				"--model", "grok-4.7-high",
				"--workspace", skillDir,
				prompt,
			)
			cmd.Dir = skillDir
			out, err := cmd.CombinedOutput()
			if err != nil {
				text := string(out)
				if len(text) > 2000 {
					text = text[len(text)-2000:]
				}
				return fmt.Errorf("cursor-agent: %w: %s", err, text)
			}
			return nil
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	sk, err := svc.Learn(ctx, "https://news.ycombinator.com")
	if err != nil {
		t.Fatal(err)
	}
	if sk.Kind != "cli" {
		t.Fatalf("kind = %s", sk.Kind)
	}
	out, err := svc.Run(ctx, sk, "top", map[string]string{"limit": "3"})
	if err != nil {
		t.Fatal(err)
	}
	lines := 0
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) != "" {
			lines++
		}
	}
	t.Logf("hn output:\n%s", out)
	if lines < 1 {
		t.Fatalf("expected story titles, got %q", out)
	}
}
