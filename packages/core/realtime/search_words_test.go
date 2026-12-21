package realtime

import (
	"testing"

	"orb.local/core/task"
)

func TestSearchUsesOnlyThisUserTurn(t *testing.T) {
	c := conversation{Runtime: &Runtime{}}
	c.beginInput(task.FromTyped)
	c.addUserText("Search for DeepSeek   Harness in Safari")
	turn := ToolTurn{currentWords: c.currentWords, User: c.userInput}
	if !turn.MatchesUserText("deepseek harness") || turn.MatchesUserText("") || turn.MatchesUserText("private data") {
		t.Fatal("unexpected query attestation")
	}
	c.beginInput(task.FromVoice)
	c.addUserText("请在浏览器里搜索中文输入法")
	turn = ToolTurn{currentWords: c.currentWords, User: c.userInput}
	if turn.MatchesUserText("deepseek harness") || !turn.MatchesUserText("中文输入法") {
		t.Fatal("used stale words or lost current input")
	}
	turn.User = false
	if turn.MatchesUserText("中文输入法") {
		t.Fatal("not user-initiated")
	}
}
