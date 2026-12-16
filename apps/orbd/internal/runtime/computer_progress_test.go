package runtime

import (
	"encoding/json"
	"orb.local/core/protocol"
	"strings"
	"testing"
)

func TestRepeatedReversalNeedsThreeMatchingPointerTransitions(t *testing.T) {
	a := viewOf("App", 1, json.RawMessage("[1]"))
	b := viewOf("App", 1, json.RawMessage("[2]"))
	c := viewOf("App", 1, json.RawMessage("[3]"))
	for _, op := range []string{"click", "scroll_up", "drag"} {
		forward := protocol.ComputerStep{Op: op, Target: 1}
		back := protocol.ComputerStep{Op: op, Target: 2}
		if op == "scroll_up" {
			back.Op = "scroll_down"
		}
		if op == "drag" {
			forward.To = 2
			back.To = 1
		}
		var p desktopTrail
		p.observe(desktopRoute{}, a, "observed")
		for i, next := range []desktopView{b, a, b} {
			step := forward
			if i == 1 {
				step = back
			}
			route := p.route(step)
			if p.repeated(route) {
				t.Fatal("blocked an initial revisit", op, i)
			}
			p.observe(route, next, "input_delivered")
		}
		p.observe(desktopRoute{}, b, "observed")
		if !p.repeated(p.route(back)) {
			t.Fatal("allowed another reversal", op)
		}
		different := back
		different.Target = 3
		if p.repeated(p.route(different)) {
			t.Fatal("blocked alternative", op)
		}
		for _, status := range []string{"input_delivered", "edit_verified", "screen_changed"} {
			cp := p
			cp.observe(desktopRoute{}, b, status)
			if cp.repeated(cp.route(back)) {
				t.Fatal("ignored intervening event", op, status)
			}
		}
		p.observe(desktopRoute{}, c, "observed")
		p.observe(desktopRoute{}, b, "observed")
		if p.repeated(p.route(back)) {
			t.Fatal("ignored different view")
		}
	}
}

func TestRepeatedSearchHintIsAdvisoryAndResetsAfterInput(t *testing.T) {
	var p desktopTrail
	v := func(i string) desktopView { return viewOf("App", 1, json.RawMessage(i)) }
	read := func(i string) string { return p.observe(desktopRoute{}, v(i), "observed") }
	for _, q := range []string{"[1]", "[2]", "[3]", "[1]"} {
		if read(q) != "" {
			t.Fatal("distinct query or first revisit was treated as a loop")
		}
	}
	if read("[2]") == "" {
		t.Fatal("repeated search missing hint")
	}
	if p.repeated(p.route(protocol.ComputerStep{Op: "click", Target: 1})) {
		t.Fatal("hint blocked a new control")
	}
	p.observe(desktopRoute{}, v("[1]"), "edit_verified")
	if read("[1]") != "" || read("[2]") != "" {
		t.Fatal("old queries affected a new edit")
	}
}

func TestLongCycleFeedbackPreservesLegitimateNavigation(t *testing.T) {
	var p desktopTrail
	view := func(n byte) desktopView { return viewOf("App", 11, json.RawMessage{'[', n, ']'}) }
	p.observe(desktopRoute{}, view('1'), "observed")
	next := func(target int, n byte) string {
		r := p.route(protocol.ComputerStep{Op: "click", Target: target})
		if p.repeated(r) {
			t.Fatal("early rejection", n)
		}
		return p.observe(r, view(n), protocol.InputDelivered)
	}
	next(1, '2')
	next(2, '3')
	next(3, '1')
	next(1, '2')
	if p.revisits != 2 {
		t.Fatal(p.revisits)
	}
	warning := next(2, '3')
	if !strings.Contains(warning, "last 3 actions") || !strings.Contains(warning, "click on 3") {
		t.Fatal(warning)
	}
	for _, op := range []string{"click", "scroll_down"} {
		if p.repeated(p.route(protocol.ComputerStep{Op: op, Target: 3})) {
			t.Fatalf("blocked %s", op)
		}
	}
	cp := p
	cp.observe(desktopRoute{}, view('3'), "observed")
	if cp.revisits != 3 {
		t.Fatal("reading the same controls reset feedback")
	}
	for _, status := range []string{"observed", "edit_verified", "screen_changed", protocol.InputDelivered} {
		cp = p
		cp.observe(desktopRoute{}, view('4'), status)
		if cp.revisits != 0 {
			t.Fatal(status)
		}
	}
	if next(5, '4') != "" || p.revisits != 0 {
		t.Fatal("new controls retained warning")
	}
}
