package plugin

import (
	"fmt"
	"strings"
	"unicode"

	"orb.local/core/domain"
)

// MaxRepairRounds is how many check or eval passes a draft gets
// (self-improvement §5). The next one is reported, not proposed.
const MaxRepairRounds = 3

// HarmfulBar is the host-owned count past which a bullet may be dropped.
// The drop is itself a generation; the prompt never stores the counts.
const HarmfulBar = 3

// Bullet is one top-level prompt bullet.
type Bullet struct {
	ID   string
	Text string
	Line int
}

// BulletCount is a bullet's helpful and harmful counts on a generation.
type BulletCount struct {
	ID      string `json:"id"`
	Helpful int    `json:"helpful,omitempty"`
	Harmful int    `json:"harmful,omitempty"`
}

// Delta is how a generation changes a fragment: add, edit, or drop.
type Delta struct {
	Add  []Bullet
	Edit []Bullet
	Drop []string
}

// MayDrop reports whether a bullet is past the host-owned bar.
func MayDrop(count BulletCount) bool {
	return count.Harmful >= HarmfulBar && count.Harmful > count.Helpful
}

// ParseBullets reads a Markdown list. A trailing <!-- id: … --> names the
// bullet. A bullet without one gets a stable id from its position (b1, b2).
func ParseBullets(text string) []Bullet {
	var out []Bullet
	lineNo := 0
	for _, line := range strings.Split(text, "\n") {
		lineNo++
		trim := strings.TrimSpace(line)
		if !strings.HasPrefix(trim, "- ") && !strings.HasPrefix(trim, "* ") {
			continue
		}
		body := strings.TrimSpace(trim[2:])
		id, rest := bulletID(body, len(out)+1)
		if rest == "" {
			continue
		}
		out = append(out, Bullet{ID: id, Text: rest, Line: lineNo})
	}
	return out
}

func bulletID(body string, nth int) (string, string) {
	const mark = "<!-- id:"
	if i := strings.LastIndex(body, mark); i >= 0 {
		end := strings.Index(body[i:], "-->")
		if end > 0 {
			id := strings.TrimSpace(body[i+len(mark) : i+end])
			text := strings.TrimSpace(body[:i])
			if id != "" && text != "" && ident(id) {
				return id, text
			}
		}
	}
	return fmt.Sprintf("b%d", nth), body
}

func ident(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) {
			continue
		}
		return false
	}
	return true
}

// RenderBullets writes bullets with their ids. Counts are not included.
func RenderBullets(bullets []Bullet) string {
	var b strings.Builder
	for i, item := range bullets {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "- %s <!-- id: %s -->", strings.TrimSpace(item.Text), item.ID)
	}
	if len(bullets) > 0 {
		b.WriteByte('\n')
	}
	return b.String()
}

// Merge applies a delta to the previous bullets. Order is deterministic:
// drops, then edits, then adds. A drop needs the bar when counts are set.
func Merge(prev []Bullet, delta Delta, counts []BulletCount) ([]Bullet, error) {
	byID := map[string]Bullet{}
	var order []string
	for _, item := range prev {
		if _, ok := byID[item.ID]; ok {
			return nil, fmt.Errorf("bullet %s is repeated", item.ID)
		}
		byID[item.ID] = item
		order = append(order, item.ID)
	}
	stats := map[string]BulletCount{}
	for _, count := range counts {
		stats[count.ID] = count
	}
	for _, id := range delta.Drop {
		if _, ok := byID[id]; !ok {
			return nil, fmt.Errorf("bullet %s is not in this fragment", id)
		}
		if len(counts) > 0 && !MayDrop(stats[id]) {
			return nil, fmt.Errorf("bullet %s is not past the bar", id)
		}
		delete(byID, id)
	}
	for _, edit := range delta.Edit {
		if _, ok := byID[edit.ID]; !ok {
			return nil, fmt.Errorf("bullet %s is not in this fragment", edit.ID)
		}
		if strings.TrimSpace(edit.Text) == "" {
			return nil, fmt.Errorf("bullet %s is empty", edit.ID)
		}
		item := byID[edit.ID]
		item.Text = strings.TrimSpace(edit.Text)
		byID[edit.ID] = item
	}
	for _, add := range delta.Add {
		if add.ID == "" || !ident(add.ID) {
			return nil, fmt.Errorf("a new bullet needs an id")
		}
		if _, ok := byID[add.ID]; ok {
			return nil, fmt.Errorf("bullet %s is already there", add.ID)
		}
		if strings.TrimSpace(add.Text) == "" {
			return nil, fmt.Errorf("bullet %s is empty", add.ID)
		}
		add.Text = strings.TrimSpace(add.Text)
		byID[add.ID] = add
		order = append(order, add.ID)
	}
	var out []Bullet
	for _, id := range order {
		item, ok := byID[id]
		if !ok {
			continue
		}
		out = append(out, item)
	}
	return out, nil
}

// CheckFragment refuses a whole replacement, and, for a generation Orb
// wrote, a fragment that keeps fewer than half of the previous ids.
func CheckFragment(file, previous, next string, orbWritten bool) []domain.PluginProblem {
	prev := ParseBullets(previous)
	if len(prev) == 0 {
		return nil
	}
	got := ParseBullets(next)
	if len(got) == 0 {
		return []domain.PluginProblem{problem(file, 1, "This replaces the whole fragment.", "Edit, add, or drop bullets. Keep their ids.")}
	}
	prevIDs := map[string]bool{}
	for _, item := range prev {
		prevIDs[item.ID] = true
	}
	kept := 0
	for _, item := range got {
		if prevIDs[item.ID] {
			kept++
		}
	}
	if kept == 0 {
		line := got[0].Line
		return []domain.PluginProblem{problem(file, line, "This replaces the whole fragment.", "Edit, add, or drop bullets. Keep their ids.")}
	}
	if orbWritten && kept*2 < len(prev) {
		return []domain.PluginProblem{problem(file, got[0].Line,
			fmt.Sprintf("Keep at least half of the previous bullets. This keeps %d of %d.", kept, len(prev)),
			"Edit a bullet in place, or drop one that is past the bar.")}
	}
	return nil
}

// DropBullet removes one bullet that is past the bar. The result is the
// next generation's fragment; the caller records the generation.
func DropBullet(prev []Bullet, counts []BulletCount, id string) ([]Bullet, error) {
	var count BulletCount
	found := false
	for _, item := range counts {
		if item.ID == id {
			count = item
			found = true
		}
	}
	if !found || !MayDrop(count) {
		return nil, fmt.Errorf("bullet %s is not past the bar", id)
	}
	return Merge(prev, Delta{Drop: []string{id}}, counts)
}
