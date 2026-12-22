package cascade

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"orb.local/core/ink"
	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// The model can send just a nested ink object on an explicit drawing
// turn. Only a complete, typed single mark can take this shorthand. No
// action, target, text anchor or replacement can enter via this grammar.
const outerField = `("finish"\s*:\s*(true|false)|"op"\s*:\s*"ink")`
const styleField = `("id"\s*:\s*"[a-zA-Z0-9_-]{1,32}"|"seq"\s*:\s*0|"phase"\s*:\s*"ready"|"tool"\s*:\s*"(pen|marker)"|"color"\s*:\s*"[a-z]+"|"width"\s*:\s*[1-9][0-9]?)`

var inkHeader = regexp.MustCompile(`^\s*\{\s*(` + outerField + `\s*,\s*){0,2}"ink"\s*:\s*\{\s*(` + styleField + `\s*,\s*){2,6}"path"\s*:\s*"`)
var inkEnd = regexp.MustCompile(`^[0-9, |]+"\s*\}\s*(,\s*` + outerField + `\s*){0,2}\}\s*$`)

func decodeMark(raw string, start int) (inkPacket, bool) {
	var packet inkPacket
	if !inkEnd.MatchString(raw[start:]) {
		return packet, false
	}
	compact := strings.Join(strings.Fields(raw), "")
	for _, key := range []string{"op", "finish", "seq", "phase", "tool", "color", "width", "id"} {
		count := strings.Count(compact, `"`+key+`":`)
		if count > 1 {
			return packet, false
		}
	}
	if json.Unmarshal([]byte(raw), &packet) != nil || packet.Ink.ID == "" || packet.Ink.Tool == "" {
		return packet, false
	}
	packet.Op, packet.Ink.Phase = "ink", "ready"
	return packet, true
}

type inkPacket struct {
	Op     string     `json:"op"`
	Ink    ink.Update `json:"ink"`
	Finish *bool      `json:"finish,omitempty"`
}

type inkStream struct {
	send                 func(string) string
	call                 string
	buf                  strings.Builder
	start, consumed, seq int
	scene                ink.Scene
	invalid, attempted   bool
	stale                bool
	connected, detail    bool
	display              *ink.Update
	grid                 *tileGrid
	objects              *objectCatalog
	focusID              int
	pathDigest           [32]byte
	projected            string
	label                string
	contours             string // validated model-only geometry for revision
	last                 time.Time
}

func (p *inkStream) tool() string {
	if p.display != nil {
		return realtime.AnnotateScreen
	}
	return "computer_step"
}

// Window previews need a fresh picture check on every update. For an
// isolated display drawing, coalesce arriving points by time instead.
// The host can paint between deliveries even when the model sends bursts.
func (p *inkStream) accept(fragment llm.ToolCall) {
	if p.invalid {
		return
	}
	if p.call == "" {
		p.call = fragment.ID
	}
	limit := 22 << 10
	if p.display != nil {
		limit = 40 << 10
	}
	// Project only the first part. Other geometry is validated against
	// the complete batch before the single local commit.
	if p.display != nil && fragment.ID != "" && fragment.ID != p.call && fragment.Name == p.tool() {
		return
	}
	if p.call == "" || fragment.ID != p.call || fragment.Name != p.tool() || p.buf.Len()+len(fragment.Arguments) > limit {
		p.invalid = true
		return
	}
	p.buf.WriteString(fragment.Arguments)
	if p.display != nil {
		if p.display.Tool != "text" && p.seq < 128 && time.Since(p.last) >= 50*time.Millisecond && strings.ContainsAny(fragment.Arguments, `"}`) {
			p.previewDisplay(p.buf.String())
		}
		return
	}
	if p.seq >= 5 || !strings.Contains(fragment.Arguments, " ") {
		return
	}
	raw := p.buf.String()
	if p.start == 0 {
		loc := inkHeader.FindStringIndex(raw)
		if loc == nil {
			if len(raw) > 1024 {
				p.invalid = true
			}
			return
		}
		p.start = loc[1]
	}
	path := raw[p.start:]
	if strings.ContainsAny(path, "\"|") {
		return
	}
	end := strings.LastIndexByte(path, ' ')
	if end <= p.consumed || strings.Count(path[:end], ",") < 5<<p.seq {
		return
	}
	packet, ok := decodeMark(raw[:p.start+end]+`"}}`, p.start)
	if !ok {
		return
	}
	u := &packet.Ink
	u.Phase = "begin"
	if p.seq > 0 {
		*u = ink.Update{ID: u.ID, Seq: p.seq, Phase: "delta", Path: strings.TrimSpace(path[p.consumed:end])}
	}
	p.project(packet, end)
}

type inkReceipt struct {
	Status, ID, Error string
	Seq               int
	Finish            bool
}

func decodeInkReceipt(output string) (inkReceipt, bool) {
	var receipt inkReceipt
	err := json.Unmarshal([]byte(output), &receipt)
	return receipt, err == nil
}

func (receipt inkReceipt) stale() bool {
	code, _, _ := strings.Cut(receipt.Error, ":")
	return code == "display_changed" || code == "display_disabled"
}

func (p *inkStream) project(packet inkPacket, end int) {
	u := &packet.Ink
	next, _, err := p.scene.Apply(*u)
	if err != nil {
		return
	}
	p.attempted = true
	data, _ := json.Marshal(packet)
	output := p.send(string(data))
	receipt, valid := decodeInkReceipt(output)
	p.stale = p.display != nil && valid && receipt.stale()
	if !valid || receipt.Error != "" || receipt.Status != "ink_"+u.Phase || receipt.ID != u.ID || receipt.Seq != u.Seq {
		p.invalid = true
		return
	}
	p.last = time.Now()
	p.scene, p.consumed, p.seq = next, end, p.seq+1
}

// The full call is authoritative. An inconsistent tail or late batch ends
// the response and its frame-scoped preview. Stop always retains priority.
func (p *inkStream) finish(calls []llm.ToolCall) bool {
	if p.display != nil {
		return p.finishDisplay(calls)
	}
	if _, stop := desktopStop(calls); stop {
		return true
	}
	if p.invalid || len(calls) != 1 || calls[0].Name != p.tool() || calls[0].ID != p.call || calls[0].Arguments != p.buf.String() {
		return !p.attempted
	}
	raw := p.buf.String()
	if p.start == 0 {
		loc := inkHeader.FindStringIndex(raw)
		if loc == nil {
			return !p.attempted
		}
		p.start = loc[1]
	}
	packet, ok := decodeMark(raw, p.start)
	if !ok {
		return !p.attempted
	}
	u := &packet.Ink
	if p.attempted {
		u.Seq, u.Tool, u.Color, u.Width = p.seq, "", "", 0
	}
	return p.commit(&calls[0], packet)
}

func (p *inkStream) commit(call *llm.ToolCall, packet inkPacket) bool {
	if _, _, err := p.scene.Apply(packet.Ink); err != nil {
		return p.display == nil && !p.attempted
	}
	data, _ := json.Marshal(packet)
	call.Arguments = string(data)
	return true
}
