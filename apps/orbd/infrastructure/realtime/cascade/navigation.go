package cascade

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"regexp"
	"strings"
	"sync/atomic"

	"orb.local/core/llm"
	"orb.local/core/protocol"
)

// A provider can decline either preview. Never capture extra frames to
// establish change. Keep just a digest for the immediately preceding request
// in this response. A late callback has its own slot, never the next one's.
type windowHistory struct {
	key   string
	count int
	last  *atomic.Pointer[[sha256.Size]byte]
}

func (h *windowHistory) track(req *llm.Request) func() int {
	get := req.WindowPreview
	if get == nil {
		*h = windowHistory{}
		return nil
	}
	key := navigationKey(req.Messages)
	if key != "" && key == h.key {
		h.count++
	} else {
		h.key, h.count = key, 1
	}
	previous := h.last
	current := new(atomic.Pointer[[sha256.Size]byte])
	h.last = current
	req.WindowPreview = func(ctx context.Context) []byte {
		image := get(ctx)
		if len(image) > 0 && ctx.Err() == nil {
			digest := sha256.Sum256(image)
			current.CompareAndSwap(nil, &digest)
		}
		return image
	}
	if previous == nil || key == "" {
		return nil
	}
	before := previous.Load()
	if before == nil {
		return nil
	}
	count := h.count
	return func() int {
		after := current.Load()
		if after != nil && *before != *after {
			return count
		}
		return 0
	}
}

// Only a single matched, delivered navigation key on the same window
// qualifies. A new observation, a click or a write cannot inherit this.
func navigationKey(messages []llm.Message) string {
	call, status, ok := lastView(messages)
	if !ok || (status != protocol.InputDelivered && !strings.HasPrefix(status, "input_delivered but no visible change")) {
		return ""
	}
	var args struct{ Op, Key string }
	if json.Unmarshal([]byte(call.Arguments), &args) != nil || args.Op != "key" {
		return ""
	}
	if protocol.NavigationKey(args.Key) {
		return args.Key
	}
	return ""
}

// A different JPEG (possibly just a cursor) is never proof of an action.
// Accept one short present-tense visual readback, never a success report.
var visualLabel = regexp.MustCompile(`(?i)^[\p{L}\p{N}][\p{L}\p{N} /-]{0,55}[.。]?$`)
var visualClaim = regexp.MustCompile(`(?i)\b(?:i|we|you|and|but|is|was|are|has|have|yes|no|it|did|will|can|done|success\w*|completed?|confirmed?|changed?|updated?|moved?|advanced?|reached?|failed?|submitted?|paid|payment|reservation|transfer|booking|order|email|message|password|passcode|code|sent|delivered|purchased?|ordered?|booked?|saved?|entered?|clicked?|opened?|pressed?|published?|deleted?|replied|accepted?|approved?|rejected?)\b|(?:已|密码|验证码|完成|成功|失败|发送|提交|确认|付款|支付|保存|点击|打开|删除|输入|切换|到达|收到|操作|购买|转账)`)

func navigationReadback(progress func() int, text string) bool {
	if progress == nil || progress() == 0 {
		return false
	}
	text = strings.TrimSpace(text)
	label, prefixed := strings.CutPrefix(text, "I see ")
	if !prefixed {
		label, prefixed = strings.CutPrefix(text, "画面显示")
	}
	// A terse numbered label (page, slide, section, date) may omit
	// the introductory words. Do not admit free-form sentences.
	if !prefixed && (!strings.ContainsAny(label, "0123456789") || len(strings.Fields(label)) > 4) {
		return false
	}
	return visualLabel.MatchString(label) && !visualClaim.MatchString(label)
}
