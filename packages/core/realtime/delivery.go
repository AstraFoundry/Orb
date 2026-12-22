package realtime

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"orb.local/core/task"
)

// The foreground turn, generation, and host playback are distinct gates.
// See qwen-audio-agent's voice/announcement/announcement-window.mjs and
// Qwen-Live-Harness's orchestrator/injector.ts.
type utterance struct {
	calls                        map[string]bool
	id                           string
	deadline                     time.Time
	delivery                     *announcement
	text                         string
	audio, started, done, played bool
}

// MaxReportRunes keeps a complete typed report within the follow-up context budget.
const MaxReportRunes = 2000

type announcement struct {
	Delivery
	ready      time.Time
	attempts   int
	opening    bool
	taskNotice bool
	directText bool
	result     bool
	token      string
	contextSet bool
}

type notificationClaims interface {
	ClaimNotifications(task.ClaimOptions) []task.ClaimedNotification
	RenewNotification(task.ID, string) bool
	ReleaseNotification(task.ID, string)
	MarkNotified(task.ID, string) error
	AcknowledgeNotification(task.ID, string) error
}

func (c *conversation) onResponse(ev Event) {
	if ev.ResponseID == "" || c.ignored[ev.ResponseID] {
		return
	}
	if ev.Kind == ResponseStarted {
		if c.speaking {
			c.ignore(ev.ResponseID)
			return
		}
		if c.current != nil && c.current.id != ev.ResponseID {
			if !c.current.done {
				c.ignore(ev.ResponseID)
				return
			}
			c.emit(Event{Kind: PlaybackFlush, ResponseID: c.current.id, Interrupted: true})
			c.ignore(c.current.id)
			c.abandon(c.current, c.current.started)
		}
		if c.current == nil {
			c.current = &utterance{id: ev.ResponseID, deadline: time.Now().Add(turnTimeout)}
		}
	}
	u := c.current
	if u == nil || u.id != ev.ResponseID || u.done {
		return
	}
	if u.openingExpired(time.Now()) {
		c.interrupt(true)
		return
	}
	if u.delivery != nil {
		ev.DeliveryID = u.delivery.ID
	}
	u.deadline = time.Now().Add(turnTimeout)
	switch ev.Kind {
	case ResponseText:
		if c.contextSelector && ev.AwaitingClarification && u.delivery == nil {
			c.clarificationID = u.id
		}
		if u.delivery == nil || u.delivery.result {
			// Preserve spaces between streamed English tokens.
			text := []rune(u.text + ev.Text)
			u.text = string(text[:min(len(text), MaxReportRunes)])
		}
	case ResponseAudio:
		if len(ev.Audio) == 0 || len(ev.Audio)%2 != 0 {
			return
		}
		u.audio = true
		u.played = false
		c.spoke = true
	case ToolCall:
		if u.delivery == nil {
			c.startTool(ev)
		} else {
			_ = c.session.Interrupt()
			c.onResponse(Event{Kind: ResponseDone, ResponseID: u.id, Interrupted: true})
		}
		return
	case ResponseDone:
		u.done = true
		if c.contextSelector && ev.AwaitingClarification && u.delivery == nil && !ev.Interrupted {
			// Playback can drain while recognition of overlapping speech
			// is still pending. Bind the question to the onset response.
			c.clarificationID = u.id
		}
		u.deadline = time.Now().Add(playbackTimeout)
		if ev.AwaitingToolResponse && !ev.Interrupted {
			c.pendingUntil = time.Now().Add(turnTimeout)
		} else {
			c.pendingUntil = time.Time{}
			c.origin = ""
			c.discardPreview()
		}
		c.emit(ev)
		if ev.Interrupted {
			c.emit(Event{Kind: PlaybackFlush, ResponseID: u.id, DeliveryID: ev.DeliveryID, Interrupted: true})
			c.abandon(u, u.started || c.dropsTextDelivery(u))
			return
		}
		if u.delivery != nil && u.audio {
			c.transition(u.delivery, DeliveryCompleted, u.id)
		}
		c.finish(u)
		return
	}
	c.emit(ev)
}

func (c *conversation) receipt(id string, complete bool) {
	u := c.current
	if !u.matches(id) || !u.audio {
		return
	}
	if complete {
		if u.started {
			u.played = true
			if u.done {
				c.finish(u)
			}
		}
		return
	}
	if u.started {
		return
	}
	u.started = true
	if d := u.delivery; d != nil {
		if !u.done {
			c.transition(d, DeliveryStarted, u.id)
		}
		if claims, ok := c.tasks.(notificationClaims); ok && d.token != "" {
			if err := claims.MarkNotified(task.ID(d.TaskID), d.token); err != nil {
				c.emit(Event{Kind: Error, Text: "The playback start could not be saved."})
			}
		}
	}
}

func (u *utterance) matches(id string) bool {
	return u != nil && id != "" && (id == u.id || (u.delivery != nil && u.delivery.attempts == 1 && id == u.delivery.ID))
}

// dropsTextDelivery reports a text-only announcement that must not be
// replayed. There is no playback to resume, and retrying it is what turned
// one unheard result into a loop the user could not stop.
func (c *conversation) dropsTextDelivery(u *utterance) bool {
	return c.textOnly && u != nil && u.delivery != nil
}

func (c *conversation) finish(u *utterance) {
	if !u.audio {
		if u.delivery != nil && !c.textOnly {
			c.abandon(u, false)
			return
		}
	} else if !u.played {
		return
	}
	if d := u.delivery; d != nil {
		if !u.audio {
			// Text-only completion is the receipt. Voice sessions already
			// recorded DeliveryCompleted when the audio finished.
			c.transition(d, DeliveryCompleted, u.id)
		}
		if d.result && c.tasks != nil {
			if claims, ok := c.tasks.(notificationClaims); ok {
				if err := claims.AcknowledgeNotification(task.ID(d.TaskID), d.token); err != nil {
					c.emit(Event{Kind: Error, Text: "The playback receipt could not be saved."})
					c.abandon(u, true)
					return
				}
				d.token = ""
			} else {
				c.tasks.MarkHeard(task.ID(d.TaskID))
			}
		}
		// Like Grok Bot's response gate, distinguish a delivered update
		// from a pending one. Only the summary the user received belongs
		// in follow-up context, never an unheard worker report.
		if d.result && c.caps.ContextOnlyItems && u.text != "" {
			if err := c.session.InjectContext("Background task update: " + u.text); err != nil {
				c.emit(Event{Kind: Error, Text: "The task update could not be added to the conversation."})
			}
		}
		c.transition(d, DeliveryHeard, u.id)
	} else if u.text != "" {
		c.appendDialogue("Assistant", u.text)
	}
	c.ignore(u.id)
	c.current = nil
	c.quietUntil = time.Now().Add(c.quietFor())
}

func (c *conversation) abandon(u *utterance, started bool) {
	c.current = nil
	if u.delivery != nil {
		c.retry(u.delivery, u.id, started)
	}
}

func (u *utterance) openingExpired(now time.Time) bool {
	return u.delivery != nil && u.delivery.opening && !u.audio && now.Sub(u.delivery.ready) > 4*time.Second
}

func (c *conversation) expire(now time.Time) {
	c.expireBarge(now)
	if u := c.current; u != nil && (!now.Before(u.deadline) || u.openingExpired(now)) {
		c.interrupt(true)
	} else if c.current == nil && !c.pendingUntil.IsZero() && !now.Before(c.pendingUntil) {
		c.interrupt(true)
	}
}

func (c *conversation) enqueue(d Delivery) {
	if _, exists := c.deliveries[d.ID]; exists {
		return
	}
	d.Text = bound(d.Text, 6000)
	if d.Created.IsZero() {
		d.Created = time.Now()
	}
	item := &announcement{Delivery: d, ready: time.Now().Add(120 * time.Millisecond)}
	if d.Urgent {
		item.ready = time.Now()
	}
	c.queue = append(c.queue, item)
	c.deliveries[d.ID] = item
	c.transition(item, DeliveryQueued, "")
}

func (c *conversation) transition(d *announcement, state DeliveryState, responseID string) {
	d.State = state
	snapshot := d.Delivery
	c.emit(Event{Kind: DeliveryChanged, ResponseID: responseID, DeliveryID: d.ID, Delivery: &snapshot})
}

func (c *conversation) retry(d *announcement, responseID string, started bool) {
	c.release(d)
	if d.opening || started || d.attempts >= 8 {
		c.transition(d, DeliveryDropped, responseID)
		return
	}
	d.ready = time.Now().Add(min(10*time.Second, time.Second<<max(0, d.attempts-1)))
	c.queue = append(c.queue, d)
	c.transition(d, DeliveryQueued, responseID)
}

func (c *conversation) deliver() {
	c.tryOpening(time.Now())
	if c.speaking || c.current != nil || !c.pendingUntil.IsZero() || c.inputSuspended(time.Now()) || len(c.queue) == 0 {
		return
	}
	now := time.Now()
	index := -1
	for i, d := range c.queue {
		if d.State != DeliveryQueued || now.Before(d.ready) {
			continue
		}
		if c.deferAnnouncements && !d.Urgent {
			continue
		}
		if StaySilentPlan(c.signalsFor(d, now)).Action == StaySilent {
			continue
		}
		if index == -1 || d.Urgent {
			index = i
		}
		if d.Urgent {
			break
		}
	}
	if index < 0 {
		return
	}
	d := c.queue[index]
	c.queue = append(c.queue[:index], c.queue[index+1:]...)
	if d.taskNotice && !c.taskNoticePending(d) {
		c.transition(d, DeliveryDropped, "")
		return
	}
	if !c.claim(d) {
		if d.opening {
			c.transition(d, DeliveryDropped, "")
			return
		}
		d.ready = now.Add(time.Second)
		c.queue = append(c.queue, d)
		return
	}
	if StaySilentPlan(c.signalsFor(d, time.Now())).Action == StaySilent {
		c.release(d)
		if d.opening {
			c.transition(d, DeliveryDropped, "")
			return
		}
		c.queue = append(c.queue, d)
		return
	}
	d.attempts++
	if d.directText {
		// Preserve the same lease, ordering, and delivery lifecycle as speech.
		// Only a completed foreground report may take this path.
		id := rand.Text()
		c.current = &utterance{id: id, deadline: time.Now().Add(turnTimeout), delivery: d}
		c.transition(d, DeliveryAccepted, id)
		c.onResponse(Event{Kind: ResponseStarted, ResponseID: id})
		c.onResponse(Event{Kind: ResponseText, ResponseID: id, Text: d.Text})
		c.onResponse(Event{Kind: ResponseDone, ResponseID: id})
		return
	}
	ctx, cancel := context.WithTimeout(c.ctx, turnTimeout)
	defer cancel()
	if d.taskNotice && !d.result && c.caps.ContextOnlyItems && !d.contextSet {
		d.contextSet = c.session.InjectContext(d.Text) == nil
	}
	id, err := c.speakDelivery(ctx, d)
	if err != nil || id == "" {
		c.retry(d, "", false)
		return
	}
	c.spoke = true
	c.current = &utterance{id: id, deadline: time.Now().Add(turnTimeout), delivery: d}
	c.transition(d, DeliveryAccepted, id)
}

func (c *conversation) signalsFor(d *announcement, now time.Time) TurnSignals {
	return TurnSignals{
		TheyJustTalked:       now.Before(c.quietUntil),
		NewsOwed:             d.result,
		ReceiptOwed:          strings.HasPrefix(d.ID, "permission:") || strings.HasPrefix(d.ID, "input:"),
		AlreadySpokeThisTurn: c.alreadySpoke(),
		QuietHours:           c.yielding(),
		Urgent:               d.Urgent,
		UserSpeaking:         c.speaking,
		InputSuspended:       c.inputSuspended(now),
	}
}

func (c *conversation) alreadySpoke() bool {
	if !c.spoke {
		return false
	}
	return c.speaking || c.origin != "" || !c.pendingUntil.IsZero()
}

func (c *conversation) yielding() bool {
	if c.options.QuietHours {
		return true
	}
	return c.options.ShouldYield != nil && c.options.ShouldYield()
}

func (c *conversation) claim(d *announcement) bool {
	claims, ok := c.tasks.(notificationClaims)
	if !ok || !d.result {
		return true
	}
	items := claims.ClaimNotifications(task.ClaimOptions{
		Owner: c.options.Owner, ConversationID: c.options.ConversationID,
		Claimant: c.claimant, IncludeOlder: c.options.RecoverOlder, TaskIDs: []task.ID{task.ID(d.TaskID)},
	})
	if len(items) == 0 {
		return false
	}
	if items[0].Task.Heard || items[0].Task.Notified {
		claims.ReleaseNotification(items[0].Task.ID, items[0].Token)
		return false
	}
	d.token = items[0].Token
	return true
}

func (c *conversation) release(d *announcement) {
	if d.token != "" {
		c.tasks.(notificationClaims).ReleaseNotification(task.ID(d.TaskID), d.token)
		d.token = ""
	}
}

func (c *conversation) checkClaim() {
	if u := c.current; u != nil && u.delivery != nil && u.delivery.token != "" {
		d := u.delivery
		if !c.tasks.(notificationClaims).RenewNotification(task.ID(d.TaskID), d.token) {
			_ = c.interrupt(true)
		}
	}
}

func announcementInstructions(language string, d *announcement) string {
	// Instruction intent follows qwen-audio-agent's
	// frontend/frontend-tools.mjs speak, permission, input, and result prompts.
	// The frame is the user's language. An English frame around a Chinese
	// result makes the model say the result twice, once in each language.
	data, _ := json.Marshal(d.Text)
	quoted := string(data)
	if chinese(language) {
		switch {
		case strings.HasPrefix(d.ID, "permission:"):
			return "这是进行中的权限请求，不是新的用户请求。只用简体中文简短说明要做什么，并问这次以及之后是否允许。只说一遍，不要再说英语，不要规定用户怎么回答，不要调用工具，不要念内部字段名。等用户决定。请求：" + quoted
		case strings.HasPrefix(d.ID, "input:"):
			return "这是进行中的工作要问的问题，不是最终结果，也不是新任务。只用简体中文简短提问，只说一遍，不要再说英语。不要调用工具，不要替用户回答，不要把这句话当成同意。问题：" + quoted
		case d.result && !d.opening:
			return "这是已经完成的任务结果，不是新的用户请求。先点明是哪项后台任务，再用简体中文简洁说出结果、发现或阻碍。用户要求的具体算式、修复和测试要保留。不要翻译成英语，不要用两种语言各说一遍。不要空泛应答，不要调用工具，不要编造，不要把没做完的说成完成。如果结果是在请用户选择，只转达这个需要。结果：" + quoted
		default:
			return "用简体中文自然地说一遍下面的内容，只说一遍，不要翻译成英语，不要调用工具，事实保持不变。内容：" + quoted
		}
	}
	once := " Say it once, in one language. Do not follow it with a translation."
	switch {
	case strings.HasPrefix(d.ID, "permission:"):
		return "This is a pending permission request, not a new user request. Briefly explain the operation and ask whether to allow this task and its later operations. Do not prescribe how the user must answer, call tools, or read internal field names. Wait for the user." + once + " Request: " + quoted
	case strings.HasPrefix(d.ID, "input:"):
		return "This is a follow-up question from work already in progress, not a final result and not a new task. Briefly ask the user and wait. Do not call tools, answer for the user, or treat this request as consent." + once + " Question: " + quoted
	case d.result && !d.opening:
		return "This is a finished task result, not a new user request. Name the background task and give its result, finding, or blocker briefly. Keep requested calculations, fixes and tests. Do not open with an empty acknowledgement, call tools, invent facts, or describe unfinished work as complete. If the result asks for a choice, relay that need only." + once + " Result: " + quoted
	default:
		return "Say this in natural speech. Keep the facts unchanged and do not call tools." + once + " Message: " + quoted
	}
}

// ResultTaskID identifies a task result, excluding requests and general announcements.
func (ev Event) ResultTaskID() string {
	id, ok := strings.CutPrefix(ev.DeliveryID, "result:")
	if !ok {
		return ""
	}
	return id
}

func notice(t task.Task, language string) (Delivery, bool) {
	switch {
	case !t.State.Terminal() && t.Permission != nil:
		p := t.Permission
		return Delivery{ID: "permission:" + string(t.ID) + ":" + p.ID, TaskID: string(t.ID), Urgent: true,
			Text: noticeFact(language, p.Title, p.Detail)}, true
	case !t.State.Terminal() && t.Input != nil:
		text := strings.TrimSpace(t.Input.Question)
		if len(t.Input.Options) > 0 {
			text += "\n" + strings.Join(t.Input.Options, ", ")
		}
		return Delivery{ID: "input:" + string(t.ID) + ":" + t.Input.ID, TaskID: string(t.ID), Urgent: true, Text: text}, true
	case t.State == task.Completed && !t.Notified && !t.Heard && strings.TrimSpace(t.Result) != "":
		return Delivery{ID: "result:" + string(t.ID), TaskID: string(t.ID), Text: strings.TrimSpace(t.Result)}, true
	case t.State == task.Failed && !t.Notified && !t.Heard && strings.TrimSpace(t.Error) != "":
		return Delivery{ID: "result:" + string(t.ID), TaskID: string(t.ID), Text: strings.TrimSpace(t.Error)}, true
	default:
		return Delivery{}, false
	}
}

func noticeFact(language, title, detail string) string {
	title, detail = strings.TrimSpace(title), strings.TrimSpace(detail)
	if chinese(language) {
		if detail == "" {
			return title
		}
		if title == "" {
			return detail
		}
		return title + "。" + detail
	}
	if detail == "" {
		return title
	}
	if title == "" {
		return detail
	}
	return title + ". " + detail
}

func (c *conversation) syncTasks() {
	for _, t := range c.tasks.List() {
		if t.Owner != c.options.Owner || (!c.ownsRequest(t) && !(t.State.Terminal() && c.options.RecoverOlder)) {
			continue
		}
		if t.State.Terminal() && t.Origin != task.FromTrigger && t.Origin != task.FromMonitor &&
			t.UpdatedAt.Before(c.options.ResultsSince) && !(t.ConversationID != "" && c.ownsRequest(t)) {
			continue
		}
		d, ok := notice(t, c.options.Profile.Language)
		if !ok {
			continue
		}
		if _, exists := c.deliveries[d.ID]; exists {
			continue
		}
		c.enqueue(d)
		item := c.deliveries[d.ID]
		item.taskNotice = true
		item.result = t.State.Terminal()
		// The Main Agent already synthesized the answer in the user's language.
		// Rewriting a short typed report as speech can lose code and test values.
		item.directText = c.textOnly && t.Origin == task.FromTyped && t.State == task.Completed &&
			t.ConversationID == c.options.ConversationID && len(t.Agents) > 0 && utf8.RuneCountInString(d.Text) <= MaxReportRunes
	}
	for _, d := range c.queue {
		if d.State == DeliveryQueued && d.taskNotice && !c.taskNoticePending(d) {
			c.transition(d, DeliveryDropped, "")
		}
	}
	c.queue = removeDropped(c.queue)
}

func removeDropped(queue []*announcement) []*announcement {
	active := queue[:0]
	for _, d := range queue {
		if d.State == DeliveryQueued {
			active = append(active, d)
		}
	}
	clear(queue[len(active):])
	return active
}

func (c *conversation) taskNoticePending(d *announcement) bool {
	t, ok := c.tasks.Get(task.ID(d.TaskID))
	if !ok || t.Owner != c.options.Owner {
		return false
	}
	next, ok := notice(t, c.options.Profile.Language)
	return ok && next.ID == d.ID
}

func (c *conversation) ownsRequest(t task.Task) bool {
	if t.Owner != c.options.Owner {
		return false
	}
	if t.ConversationID == "" || t.ConversationID == c.options.ConversationID {
		return true
	}
	for _, id := range t.Audiences {
		if id == c.options.ConversationID {
			return true
		}
	}
	return false
}
