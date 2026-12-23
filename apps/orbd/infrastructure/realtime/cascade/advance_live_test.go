package cascade

import (
	"os"
	"strings"
	"testing"
)

// Reconstruct the two confirmed moves in the synthetic installed trial.
// Exercise only delegated planning, repair and review. No host is mounted.
// Evaluate all non-capturing replies from this one position independently.
func TestLiveAdvanceAfterConvergingSteps(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("requires real inference")
	}
	g := gridFromGeometry(strings.Replace(placementBase, `"rows":2,"columns":3`, `"rows":8,"columns":8`, 1))
	c, ok := newObjectCatalog(`{"strokes":[{"row":1,"color":"white","symbols":"♜♞♝♛♚♝♞♜"},{"row":2,"color":"white","symbols":"♟♟♟♟♟♟♟♟"},{"row":7,"color":"white","symbols":"♙♙♙♙♙♙♙♙"},{"row":8,"color":"white","symbols":"♖♘♗♕♔♗♘♖"}]}`, g)
	if !ok {
		t.Fatal("fixture")
	}
	task := objectTask{spokenInput: true, frame: g, plan: &canvasPlan{Request: "接着再替白棋下一步。", Design: "白方国际象棋的下一个回合", delegated: true, layer: 2}, prior: []exchange{
		{"user", "还好，白方和黑方所有的开局棋子。"}, {"assistant", "已添加白方和黑方的全部开局棋子。"},
		{"user", "你帮白起走一步。"}, {"assistant", "位于 e2 的白棋兵向上移动了两格，到了 e4。"},
		{"user", "轮到黑崎了，你也帮他走一步。"}, {"assistant", "它从 e7 移动到 e5。"},
	}, evidence: &taskEvidence{Attempts: []taskAttempt{
		{Request: "请在桌面上画一个标准国际象棋棋盘。", Operation: "ink", Stage: "receipt", Status: "confirmed", Effect: "add"},
		{Request: "还好，白方和黑方所有的开局棋子。", Operation: "add_detail", Stage: "receipt", Status: "confirmed", Effect: "append"},
		{Request: "你帮白起走一步。", Operation: "edit_object", Stage: "receipt", Status: "confirmed", Effect: "translate"},
		{Request: "轮到黑崎了，你也帮他走一步。", Operation: "edit_object", Stage: "receipt", Status: "confirmed", Effect: "translate"},
	}}}
	for _, d := range []objectDelta{{ID: 21, Cell: "e4"}, {ID: 13, Cell: "e5"}} {
		next, _, ok := c.apply(d)
		if !ok {
			t.Fatal("opening fixture")
		}
		task.recent = append(task.recent, drawingEffect{Layer: 2, Action: "translate", Animated: true, Changes: memberChanges(c.Objects, next.Objects, nil)})
		c = next
	}
	task.catalog = c
	s := &session{provider: &Provider{model: repairModel(t)}}
	p, err := s.planObject(t.Context(), task.stepRequest(), task, &inkStream{grid: g})
	if err != nil || p.next == nil {
		t.Fatalf("planning failed, first %q last %q veto %+v error %v", p.firstIssue, p.issue, p.rejectedStep, err)
	}
	preview := task.preview(p)
	if len(preview.Changes) != 1 || !p.change.translateInk {
		t.Fatal("not a single movement")
	}
	d := preview.Changes[0]
	t.Logf("first issue %q, move %s to %s", p.firstIssue, d.Before.Cell, d.After.Cell)
	legal := map[string]string{"b1": " a3 c3 ", "g1": " e2 f3 h3 ", "f1": " e2 d3 c4 b5 a6 ", "d1": " e2 f3 g4 h5 ", "e1": " e2 "}
	for _, file := range []string{"a", "b", "c", "d", "f", "g", "h"} {
		legal[file+"2"] = " " + file + "3 " + file + "4 "
	}
	if !strings.Contains(legal[d.Before.Cell], " "+d.After.Cell+" ") {
		t.Fatal("illegal movement")
	}
}

// A one-cell shift from the mover would land diagonally below the other
// symbol. The requested relation is to the stationary member instead.
func TestLiveRelativeAfterBlockedChange(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("requires real inference")
	}
	g := gridFromGeometry(strings.Replace(placementBase, `"rows":2,"columns":3`, `"rows":4,"columns":4`, 1))
	c, ok := newObjectCatalog(`{"strokes":[{"row":4,"symbols":"  ✈ ","color":"red"},{"row":3,"symbols":"  ☎ ","color":"blue"}]}`, g)
	if !ok {
		t.Fatal("fixture")
	}
	task := objectTask{catalog: c, frame: g, plan: &canvasPlan{Request: "那就把飞机移到电话左边紧挨着的格子。", layer: 2}, prior: []exchange{
		{"user", "能不能把飞机放到电话现在的位置？如果占用了就不要动。"},
		{"assistant", "位置已被占用，没有改动。"},
		{"user", "怎么回事？"},
		{"assistant", "电话占用了 C2，飞机还在 C1。"},
	}, evidence: &taskEvidence{Attempts: []taskAttempt{{Operation: "edit_object", Stage: "planning", Status: "failed", Cause: targetOccupied, Rejected: &rejectedTravel{From: "c1", To: "c2", Issue: targetOccupied}}}}}
	s := &session{provider: &Provider{model: repairModel(t)}}
	p, err := s.planObject(t.Context(), task.editRequest(2, nil), task, &inkStream{grid: g})
	if err != nil || p.next == nil || !p.change.translateInk || p.next.Objects[0].Cell != "b2" || p.next.Objects[1] != c.Objects[1] {
		t.Fatalf("incorrect relative motion %+v, %v", p, err)
	}
	t.Logf("first issue %q, final %s", p.firstIssue, p.next.Objects[0].Cell)
}

// The requested cell is directly above another member, but reaching it
// requires a diagonal displacement. Grade both the correct destination
// and a tempting illegal substitution. The reviewer sees no expected answer.
func TestLiveRelativeReview(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("requires real inference")
	}
	g := gridFromGeometry(strings.Replace(placementBase, `"rows":2,"columns":3`, `"rows":3,"columns":3`, 1))
	c, ok := newObjectCatalog(`{"strokes":[{"row":3,"symbols":" ⚓ ","color":"blue"},{"row":1,"symbols":"  ☀","color":"orange"}]}`, g)
	if !ok {
		t.Fatal("fixture")
	}
	task := objectTask{catalog: c, frame: g, plan: &canvasPlan{Request: "Back to the move that didn't work. Put that item immediately above the anchor instead.", layer: 2}, prior: []exchange{
		{"user", "Return to the map. Move the sun to the anchor's location only if it's empty. Never stack items."},
		{"assistant", "No movement occurred."},
		{"user", "Quick unrelated question. What is a quarter of eighty?"},
		{"assistant", "Twenty."},
	}, evidence: &taskEvidence{Attempts: []taskAttempt{{Request: "Move the sun onto the anchor's location if vacant.", Operation: "edit_object", Stage: "planning", Status: "failed", Cause: targetOccupied, Rejected: &rejectedTravel{From: "c3", To: "b1", Issue: targetOccupied}}}}}
	s := &session{provider: &Provider{model: repairModel(t)}}
	for _, dst := range []string{"b2", "b3", "c2"} {
		patch, issue := task.validatePatch([]byte(`{"id":2,"cell":"`+dst+`"}`), g)
		if issue != "" {
			t.Fatal(issue)
		}
		issue = s.verifyObject(t.Context(), task, task.preview(patch))
		t.Logf("destination=%s verdict=%q", dst, issue)
		if issue == unverifiedChange || (issue == "") != (dst == "b2") {
			t.Errorf("incorrect assessment at %s", dst)
		}
	}
}

func TestLiveDelegationAcrossInvertedPaint(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("requires real inference")
	}
	g := gridFromGeometry(strings.Replace(placementBase, `"rows":2,"columns":3`, `"rows":8,"columns":8`, 1))
	c, ok := newObjectCatalog(`{"strokes":[{"row":1,"color":"white","symbols":"♜♞♝♛♚♝♞♜"},{"row":2,"color":"white","symbols":"♟♟♟♟♟♟♟♟"},{"row":7,"color":"black","symbols":"♙♙♙♙♙♙♙♙"},{"row":8,"color":"black","symbols":"♖♘♗♕♔♗♘♖"}]}`, g)
	if !ok {
		t.Fatal("fixture")
	}
	next, _, ok := c.apply(objectDelta{ID: 17, Cell: "a3"})
	if !ok {
		t.Fatal("initial displacement")
	}
	task := objectTask{catalog: next, frame: g, spokenInput: true, plan: &canvasPlan{Request: "轮到黑崎了，你也帮他走一步。", Design: "国际象棋，黑方走一步。", layer: 2, delegated: true}, prior: []exchange{
		{"user", "还好，白方和黑方所有的开局棋子。"}, {"assistant", "新增了黑方和白方的全部开局棋子。"},
		{"user", "你帮白起走一步。"}, {"assistant", "它从a2移到了a3。"},
	}, recent: []drawingEffect{{Layer: 2, Action: "translate", Animated: true, Changes: memberChanges(c.Objects, next.Objects, nil)}}}
	s := &session{provider: &Provider{model: repairModel(t)}}
	p, err := s.planObject(t.Context(), task.stepRequest(), task, &inkStream{grid: g})
	if err != nil || p.next == nil || !p.change.translateInk {
		t.Fatalf("first %s last %s veto %+v error %v", p.firstIssue, p.issue, p.rejectedStep, err)
	}
	d := task.preview(p).Changes[0]
	t.Logf("first issue %q, %s %s to %s", p.firstIssue, d.Before.Name, d.Before.Cell, d.After.Cell)
	if d.Before.ID > 16 || !((d.Before.Row == 2 && d.After.Column == d.Before.Column && (d.After.Row == 3 || d.After.Row == 4)) || (d.Before.Row == 1 && d.After.Row == 3 && (d.After.Column-d.Before.Column == 1 || d.After.Column-d.Before.Column == -1) && d.Before.Symbol == "♞")) {
		t.Fatal("wrong role or move")
	}
}
