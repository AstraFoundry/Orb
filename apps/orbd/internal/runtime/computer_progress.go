package runtime

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"

	"orb.local/core/protocol"
)

// WebArena's early_stop compares equivalent actions. On the desktop the
// same button can advance through many distinct pages. Compare transitions
// between observed views instead. Never send the digest to the provider.
type desktopView struct {
	app     string
	surface uint32
	items   [sha256.Size]byte
}

func viewOf(app string, surface uint32, items json.RawMessage) desktopView {
	if len(items) == 0 || string(items) == "null" {
		return desktopView{}
	}
	return desktopView{app, surface, sha256.Sum256(items)}
}

type desktopRoute struct {
	from       desktopView
	op         string
	target, to int
}

type desktopEffect struct {
	after     desktopView
	count     int
	unchanged bool
}

// One instance per user turn. The desktop round limit bounds both maps.
type desktopTrail struct {
	current desktopView
	last    map[desktopView]desktopRoute
	results map[desktopRoute]desktopEffect
	blocked int
	// Track which projections have appeared since the latest input.
	reads   map[desktopView]bool
	returns int
	// Returning to known views may be necessary for a multi-item edit.
	// Use this only for feedback. It never authorizes or refuses input.
	revisits int
	// Keep only the last three delivered pointer transitions. An immediately
	// repeated reversal requires an exact A→B, B→A, A→B path.
	recent [3]desktopRoute
}

func (p *desktopTrail) route(step protocol.ComputerStep) desktopRoute {
	if p.current == (desktopView{}) {
		return desktopRoute{}
	}
	// An input method or caret can advance without changing any visible
	// item. Do not infer cycles from repeated typing or keyboard events.
	switch step.Op {
	case "click", "double_click", "right_click", "scroll_down", "scroll_up", "drag":
		if step.Target > 0 {
			return desktopRoute{p.current, step.Op, step.Target, step.To}
		}
	}
	return desktopRoute{}
}

func (p *desktopTrail) repeated(route desktopRoute) bool {
	r := p.results[route]
	// One revisit may be needed to recover after opening the wrong
	// control. A third pass after two identical results is a cycle.
	return r.unchanged || r.count >= 2 || p.reversesAgain(route)
}

func (p *desktopTrail) reversesAgain(route desktopRoute) bool {
	a, b, c := p.recent[0], p.recent[1], p.recent[2]
	return route.op != "" && a.op != "" && a == c && b == route && a.from != b.from &&
		p.current == b.from && p.results[a].after == b.from && p.results[b].after == a.from
}

func (p *desktopTrail) observe(route desktopRoute, next desktopView, status string) string {
	pointer := route.op != "" && strings.HasPrefix(status, "input_delivered")
	if !pointer && (status != "observed" || next != p.current) {
		p.recent = [3]desktopRoute{}
		p.revisits = 0
	}
	if status != "observed" {
		clear(p.reads)
		p.returns = 0
	} else if next != (desktopView{}) && p.reads[next] {
		p.returns++
	}
	p.current = next
	if next == (desktopView{}) {
		return ""
	}
	if p.reads == nil {
		p.reads = make(map[desktopView]bool)
	}
	p.reads[next] = true
	if status == "observed" && p.returns >= 2 {
		return "These controls have already been inspected. Repeating the same search will not establish success. Use the current items or explain what you could not verify."
	}
	if pointer {
		if p.results == nil {
			p.results = make(map[desktopRoute]desktopEffect)
			p.last = make(map[desktopView]desktopRoute)
		}
		if _, seen := p.last[next]; seen && next != route.from {
			p.revisits++
		} else {
			p.revisits = 0
		}
		effect := p.results[route]
		if effect.after != next {
			effect = desktopEffect{after: next}
		}
		effect.count++
		effect.unchanged = strings.HasPrefix(status, "input_delivered but no visible change")
		p.recent = [3]desktopRoute{p.recent[1], p.recent[2], route}
		if effect.count == 1 && !effect.unchanged {
			p.blocked = 0
		}
		p.results[route] = effect
		p.last[route.from] = route
	}
	prior, seen := p.last[next]
	if !seen || next == route.from {
		return ""
	}
	// Only identify an ordinal when the exact same projection is current.
	if p.reversesAgain(prior) {
		return fmt.Sprintf("Repeating %s on %d would return to the previous view again. Use a different control or report what remains unverified.", prior.op, prior.target)
	}
	if p.revisits >= 3 {
		return fmt.Sprintf("The last %d actions returned to previously seen controls. You already tried %s on %d in this view. Check which requested changes remain in the current view. Avoid toggling an active choice or repeating a search. Continue only with a justified next step, otherwise say what remains unverified.", p.revisits, prior.op, prior.target)
	}
	if prior.to != 0 {
		return fmt.Sprintf("This view returned. You already tried %s from %d to %d here. Avoid a loop.", prior.op, prior.target, prior.to)
	}
	return fmt.Sprintf("This view returned. You already tried %s on %d here. Avoid a loop.", prior.op, prior.target)
}
