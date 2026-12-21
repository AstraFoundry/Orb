package cascade

import (
	"encoding/json"
	"orb.local/core/llm"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"orb.local/core/realtime"
)

// DesktopContinuation follows a local conversation across voice and typed
// sessions. Like the canvas pending request, this holds an intention only.
// A host refusal, uncertain delivery or earlier input cannot create one.
type DesktopContinuation struct {
	mu         sync.Mutex
	generation uint64
	pending    blockedRequest
	recent     []llm.Message
	app        string
	expires    time.Time
}

type blockedRequest struct {
	request, mode, app string
	until              time.Time
}

func (d *DesktopContinuation) take(text string) (uint64, blockedRequest) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.generation++
	p := d.pending
	d.pending = blockedRequest{}
	if time.Now().Before(p.until) && resumeWords(text) {
		return d.generation, p
	}
	return d.generation, blockedRequest{}
}

func resumeWords(text string) bool {
	text = strings.ToLower(strings.TrimRight(strings.TrimSpace(text), "。.!！"))
	switch text {
	case "继续", "继续吧", "继续刚才的任务", "继续执行", "打开了", "已经打开了", "开启了", "已经开启了", "已开启", "授权了", "已授权", "已经授权了", "权限开了", "continue", "please continue", "resume", "go ahead", "it's enabled", "i enabled it", "permission granted":
		return true
	}
	for _, prefix := range []string{"打开了", "我打开了", "已经打开了", "开启了", "已经开启了", "已开启", "授权了", "已授权", "已经授权了", "权限开了", "我已经授权了", "权限已经给了", "已经给权限了", "电脑控制已开启", "电脑控制打开了", "permission granted", "i enabled it"} {
		if rest, ok := strings.CutPrefix(text, prefix); ok {
			switch strings.TrimLeft(rest, " ，,。.!！") {
			case "继续", "继续吧", "继续执行", "继续刚才的任务", "continue", "please continue", "resume":
				return true
			}
		}
	}
	return false
}

func (d *DesktopContinuation) remember(r *response) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if r.generation == d.generation {
		d.pending = r.blocked
	}
}

func controlOff(output string) bool {
	var result struct{ Status, Error string }
	if json.Unmarshal([]byte(output), &result) != nil || result.Status != "" {
		return false
	}
	code, _, _ := strings.Cut(result.Error, ":")
	return code == "off"
}

func (r *response) block(request string, choice turnContext) {
	if utf8.RuneCountInString(request) > 2000 {
		return
	}
	switch choice.Mode {
	case "launch":
		if choice.Subject == "" || !strings.Contains(strings.ToLower(request), strings.ToLower(choice.Subject)) {
			return
		}
	case "control", "inspect", "guide":
		// Do not relax the runtime's separate input and file constraints.
		if realtime.RequestedCapture(request) != (realtime.CaptureRequest{}) || realtime.MentionsSave(request) || realtime.KeyboardOnly(request) || realtime.OverlayOnly(request) {
			return
		}
	default:
		return
	}
	until := r.resume.until
	if until.IsZero() {
		until = time.Now().Add(3 * time.Minute)
	}
	r.blocked = blockedRequest{request: request, mode: choice.Mode, app: choice.Subject, until: until}
}

// Keep a short verbal context across the daemon's separate microphone and
// typed sessions. Never copy tool payloads, images, plans, or approvals.
func (d *DesktopContinuation) reference(generation uint64) ([]llm.Message, string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if generation != d.generation || time.Now().After(d.expires) {
		return nil, ""
	}
	return slices.Clone(d.recent), d.app
}

func (d *DesktopContinuation) publish(r *response, dialogue []llm.Message, stop bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if r.generation != d.generation {
		return
	}
	if stop || time.Now().After(d.expires) {
		d.recent = nil
		d.app = ""
	}
	if stop {
		return
	}
	d.expires = time.Now().Add(3 * time.Minute)
	d.app = r.desktopApp
	for _, m := range dialogue {
		if (m.Role == "user" || m.Role == "assistant") && len(m.ToolCalls) == 0 && m.Content != "" {
			d.recent = append(d.recent, llm.Message{Role: m.Role, Content: keepTail(m.Content, 600)})
		}
	}
	for len(d.recent) > 10 || len(d.recent) > 0 && d.recent[0].Role != "user" {
		d.recent = d.recent[1:]
	}
}
