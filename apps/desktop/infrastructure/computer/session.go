// Package computer owns a temporary, user-started Mac control session.
package computer

import (
	"context"
	"crypto/rand"
	"errors"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"orb.local/core/inputgate"
	"orb.local/core/protocol"
)

type Item struct {
	LinkURL        string `json:"-"` // Private native destination for stale checks. Never expose URL parameters to the model.
	SearchField    bool   `json:"search_field,omitempty"`
	AddressBar     bool   `json:"address_bar,omitempty"`
	Sidebar        bool   `json:"sidebar,omitempty"`
	NativeSelect   bool   `json:"native_select,omitempty"`
	Empty          bool   `json:"empty,omitempty"`
	StyleBefore    string `json:"style_before,omitempty"`
	LeftLabel      string `json:"left_label,omitempty"`
	LastEditLine   int    `json:"last_edit_line,omitempty"`
	ID             int    `json:"id"`
	Role           string `json:"role"`
	Label          string `json:"label"`
	Value          string `json:"value,omitempty"`
	Truncated      bool   `json:"truncated,omitempty"`
	ScrollY        string `json:"scroll_y,omitempty"`
	SelectionStyle string `json:"selection_style,omitempty"`
	SelectedText   string `json:"selected_text,omitempty"`
	Selected       bool   `json:"selected,omitempty"`
	Focused        bool   `json:"focused,omitempty"`
	RangeEditable  bool   `json:"range_editable,omitempty"`
	InsertOnly     bool   `json:"insert_only,omitempty"`
	ReadOnly       bool   `json:"read_only,omitempty"`
	KeyboardInput  bool   `json:"keyboard_input,omitempty"`
	keyboardLine   string
	keyboardBound  bool
	VisualOnly     bool   `json:"visual_only,omitempty"`
	Icon           string `json:"icon,omitempty"`
	X, Y, W, H     int
}

type Window struct {
	Dialog     bool
	NoPreview  bool
	App        string
	Name       string
	Title      string // Host-only AX window title. Never returned in Result.
	Edited     *bool  // Native AXEdited. Absence is unknown.
	ID         uint32
	X, Y, W, H int
	Items      []Item
}

type Result struct {
	Projection    string `json:"projection,omitempty"`
	Translated    bool   `json:"translated,omitempty"`
	Retired       bool   `json:"retired,omitempty"`
	ObservedBytes int    `json:"observed_bytes,omitempty"`
	// Local diagnostics are consumed by orbd, never by the model.
	Timing     *protocol.ComputerTiming `json:"timing,omitempty"`
	Diagnostic string                   `json:"diagnostic,omitempty"`
	Total      int                      `json:"total,omitempty"`
	Sharing    bool                     `json:"sharing,omitempty"`
	Dialog     bool                     `json:"dialog,omitempty"`
	Status     string                   `json:"status"`
	LastPoint  int                      `json:"last_point,omitempty"`
	Surface    uint32                   `json:"surface,omitempty"`
	App        string                   `json:"app,omitempty"`
	Frame      string                   `json:"frame,omitempty"`
	Items      []Item                   `json:"items,omitempty"`
}

type Review struct {
	Navigation      bool // Determined from native evidence, never from a model label.
	Browse          bool // Eligible for explicit task-scoped browsing only.
	Scope, Bundle   string
	App, Op, Detail string
}

type Driver interface {
	Read(context.Context) (Window, error)
	Invoke(context.Context, Window, protocol.ComputerStep) error
}

type Session struct {
	ActivityGuard
	controlID       uint64
	ForegroundApp   func() string
	composing       atomic.Bool
	independent     map[context.Context]context.CancelFunc
	sequence        uint64
	warm            chan struct{}
	published       chan struct{}
	reviewing       bool
	invalidation    uint64
	BackgroundRead  func(context.Context) (Window, error)
	LiveCapture     func(context.Context, Window) ([]byte, error)
	latest          livePicture
	Paint           Painter
	OverlayRevision func() uint64
	frameRevision   uint64
	board           board

	// The host changes the generation on every toggle. Odd means sharing.
	Sharing       func() uint64
	Front         func(context.Context, Window) bool
	previewLease  uint64
	picturedLease uint64
	picturedIcons uint64
	picture       pictureProof
	observed      time.Time
	unstableUntil time.Time
	unstableLease uint64

	// Only the current serialized observation or an explicit local
	// approval may establish the baseline for manual input.
	InputGeneration func() uint64
	approvedInput   atomic.Uint64
	sampledInput    uint64

	// Pace is host-owned. A tool cannot change the user's timing preference.
	Pace    func() time.Duration
	Capture func(context.Context, Window, bool) (string, error)

	ResolveApp func(context.Context, string) AppTarget
	OpenApp    func(context.Context, AppTarget, uint64) bool
	Visible    func(context.Context) FocusTarget
	Activate   func(context.Context, FocusTarget) bool
	screen     screenTarget
	Driver     Driver
	Review     func(context.Context, Review) bool
	// Steps and one-shot previews own this lane exclusively. Sampling
	// and withdrawing an unfinished layer can overlap each other. Neither
	// issues a frame. The state mutex protects publication and withdrawal.
	lane            sync.RWMutex
	mu              sync.Mutex
	ctx             context.Context
	cancel          context.CancelFunc
	last            time.Time
	live            bool
	frame           string
	keyboardPending bool   // One verified, unsubmitted echo in the current window.
	searchScope     string // One verified search or homepage edit, bound to this user turn.
	query           string
	window          Window
	pointed         Item
	edit            editLocation
	cached          Window
	sampled         time.Time
}

func (s *Session) inputGeneration() uint64 {
	if s.InputGeneration != nil {
		return s.InputGeneration()
	}
	return 0
}

// ApproveInput records explicit consent at the UI event, before the
// review callback returns. An automatic action must keep the old baseline.
func (s *Session) ApproveInput() {
	s.approvedPointer.Store(s.pointerGeneration())
	s.approvedInput.Store(s.inputGeneration())
}

// InputChanged is safe to poll during a driver invocation.
func (s *Session) InputChanged() bool {
	return s.Composing() || s.approvedInput.Load() != s.inputGeneration() || s.activityChanged()
}

// The local pacing preference is a chance to take over before dispatch.
// Poll at the same cadence as AUV so a takeover can skip the next walk.
func (s *Session) waitForInput(ctx context.Context) string {
	if s.InputChanged() {
		return "user_takeover_or_screen_changed: stop"
	}
	if s.Pace == nil {
		return ""
	}
	delay := min(time.Second, max(0, s.Pace()))
	timer := time.NewTimer(delay)
	defer timer.Stop()
	var ticks <-chan time.Time
	if s.InputGeneration != nil && delay > takeoverInterval {
		ticker := time.NewTicker(takeoverInterval)
		defer ticker.Stop()
		ticks = ticker.C
	}
	for {
		select {
		case <-ctx.Done():
			return "interrupted"
		case <-timer.C:
			if ctx.Err() != nil {
				return "interrupted"
			}
			if s.InputChanged() {
				return "user_takeover_or_screen_changed: stop"
			}
			return ""
		case <-ticks:
			if s.InputChanged() {
				return "user_takeover_or_screen_changed: stop"
			}
		}
	}
}

func (s *Session) Start(live bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stop()
	s.controlID++
	s.begin(live, false)
}

func (s *Session) begin(live, paused bool) {
	s.ctx, s.cancel = context.WithCancel(context.Background())
	s.published = make(chan struct{})
	s.warm = make(chan struct{}, 1)
	s.last = time.Now()
	s.live = live
	s.composing.Store(paused)
	if live && !paused {
		go s.sample(s.ctx)
	}
}

func (s *Session) stop() {
	for _, cancel := range s.independent {
		cancel()
	}
	clear(s.independent)
	s.composing.Store(false)
	if s.cancel != nil {
		s.cancel()
	}
	s.ctx = nil
	s.screen = screenTarget{}
	s.reviewing = false
	s.latest = livePicture{}
	s.board = board{}
	s.live = false
	s.cancel = nil
	s.frame = ""
	s.searchScope = ""
	s.keyboardPending = false
	s.previewLease, s.picturedLease, s.picturedIcons = 0, 0, 0
	s.picture = pictureProof{}
	s.observed = time.Time{}
	s.unstableUntil, s.unstableLease = time.Time{}, 0
	s.query = ""
	s.window = Window{}
	s.edit = editLocation{}
	s.pointed = Item{}
	s.cached = Window{}
	s.sampled = time.Time{}
}

func (s *Session) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stop()
}

func (s *Session) Active() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activeLocked()
}

func (s *Session) activeLocked() bool {
	if s.ctx != nil && time.Since(s.last) > 3*time.Minute {
		s.stop()
	}
	return s.ctx != nil
}

func (s *Session) Composing() bool { return s.composing.Load() }

// SetComposing revokes the old work context, including queued reads and
// approvals. Clearing the draft starts a new observation epoch. It cannot
// release old work. Keep only confirmed marks for later revalidation.
func (s *Session) SetComposing(active bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Composing() == active || active && s.ctx == nil && len(s.independent) == 0 {
		return false
	}
	running, live, marks := s.ctx != nil, s.live, s.board
	s.stop()
	if running {
		s.board = marks
		s.begin(live, active)
		if marks.scene.Preview != nil {
			// The native renderer may require the main thread. Never wait for
			// the input lane in a composer callback.
			go s.withdrawDraftPreview(s.ctx, marks.frame)
		}
	} else {
		s.composing.Store(active)
	}
	return true
}

// WithControl binds independent drawing and screen reads to local takeover,
// even when no app control session is running. It cannot open a session.
func (s *Session) WithControl(ctx context.Context) (context.Context, context.CancelFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	child, cancel := context.WithCancel(ctx)
	if s.Composing() {
		cancel()
		return child, cancel
	}
	if s.independent == nil {
		s.independent = make(map[context.Context]context.CancelFunc)
	}
	s.independent[child] = cancel
	return child, func() {
		cancel()
		s.mu.Lock()
		delete(s.independent, child)
		s.mu.Unlock()
	}
}

func (s *Session) current() context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.activeLocked() || s.Composing() {
		return nil
	}
	return s.ctx
}

// Called with s.mu held.
func (s *Session) sharingLease() uint64 {
	if s.live && s.Sharing != nil {
		return s.Sharing()
	}
	return 0
}

// The Mac can decline a passive observation before asking a lazy list
// for any controls. Never retry that decision with an interactive read.
func (s *Session) backgroundWindow(ctx context.Context) (Window, error) {
	if s.BackgroundRead != nil {
		return s.BackgroundRead(ctx)
	}
	return s.Driver.Read(ctx)
}

// Coalesce local live reads. Never queue stale samples behind an action.
func (s *Session) sample(ctx context.Context) {
	s.mu.Lock()
	if s.ctx != ctx {
		s.mu.Unlock()
		return
	}
	warm := s.warm
	s.mu.Unlock()
	const interval = 500 * time.Millisecond
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-warm:
		}
		// A preview is a one-shot read. A background walk holding
		// the lane would discard it before the capture even starts.
		s.mu.Lock()
		// Never block on the lane while holding the state lock.
		lease := s.sharingLease()
		fence := s.invalidation
		reviewing := s.ctx == ctx && s.reviewing
		acquired := s.ctx == ctx && !s.pendingPreview() && s.lane.TryRLock()
		s.mu.Unlock()
		if !acquired {
			// A local approval can take seconds. Keep the visual feed alive on
			// the read-only path. Never renew the action token or input baseline.
			if reviewing && lease%2 == 1 && s.LiveCapture != nil && ctx.Err() == nil && s.Active() {
				p := livePicture{lease: lease, epoch: s.revision(), input: s.inputGeneration(), fence: fence}
				if w, err := s.backgroundWindow(ctx); err == nil {
					s.collect(ctx, w, p)
				}
				ticker.Reset(interval)
			}
			continue
		}
		var candidate Window
		var sample livePicture
		if ctx.Err() == nil && s.Active() {
			started := time.Now()
			input := s.inputGeneration()
			sample = livePicture{fence: fence, lease: lease, epoch: s.revision(), input: input}
			w, err := s.backgroundWindow(ctx)
			// A slow accessibility walk can outlive the tick. Drop any
			// accumulated tick and leave room for an interactive request.
			ticker.Reset(max(interval, min(time.Since(started), 5*time.Second)))
			s.mu.Lock()
			if s.ctx == ctx && fence == s.invalidation && sample.epoch == s.revision() && s.sharingLease() == lease {
				s.cached = Window{}
				s.sampled = time.Time{}
				if err != nil {
					s.latest = livePicture{}
				}
				if err != nil || !s.edit.visible(s.window, w, s.sharingLease()) {
					s.edit = editLocation{}
				}
				if err == nil {
					candidate = w
					s.cached = w
					s.sampledInput = input
					s.sampled = time.Now()
				}
			}
			s.mu.Unlock()
		}
		s.lane.RUnlock()
		s.collect(ctx, candidate, sample)
	}
}

func validText(text string) bool {
	return strings.TrimSpace(text) != "" && utf8.RuneCountInString(text) <= 120 && !strings.ContainsFunc(text, protocol.UnsafeEditorCharacter)
}

func Annotation(op string) bool {
	switch op {
	case "note", "circle", "arrow", "highlight", "clear":
		return true
	}
	return false
}

// Choose legible defaults locally. A repeated ink and fill color can
// otherwise produce an apparently empty note despite a successful receipt.
func noteInk(ink, fill string) string {
	if ink != "" && ink != fill && !(ink == "black" && fill == "") {
		return ink
	}
	switch fill {
	case "white", "yellow", "green":
		return "black"
	default:
		return "white"
	}
}

func validColor(v string) bool {
	switch v {
	case "", "blue", "red", "green", "white", "black", "yellow":
		return true
	}
	return false
}

var keys = map[string][]string{
	"address_bar": {"cmd", "l"}, "new": {"cmd", "n"}, "new_tab": {"cmd", "t"}, "open": {"cmd", "o"}, "save": {"cmd", "s"}, "undo": {"cmd", "z"},
	"zoom_in": {"cmd", "plus"}, "zoom_out": {"cmd", "-"}, "home": {"home"}, "end": {"end"},
	"page_up": {"pageup"}, "page_down": {"pagedown"},
	"document_start": {"cmd", "up"}, "document_end": {"cmd", "down"},
	"control_left": {"ctrl", "left"}, "control_right": {"ctrl", "right"},
	"next_app": {"cmd", "tab"}, "escape": {"escape"}, "space": {"space"}, "tab": {"tab"}, "shift_tab": {"shift", "tab"}, "left": {"left"}, "right": {"right"}, "up": {"up"}, "down": {"down"}, "return": {"return"}, "find": {"cmd", "f"},
}

var decimal = regexp.MustCompile(`^-?[0-9]{1,12}(?:[.][0-9]{1,8})?$`)

// Compare complete decimal fields exactly. Formatting may differ between
// the rendered editor and the accessibility value, e.g. 0.0 versus 0.
func sameDecimal(a, b string) bool {
	if !decimal.MatchString(a) || !decimal.MatchString(b) {
		return false
	}
	x, ok := new(big.Rat).SetString(a)
	y, valid := new(big.Rat).SetString(b)
	return ok && valid && x.Cmp(y) == 0
}

func documentKey(p protocol.ComputerStep) bool {
	return p.Op == "key" && (p.Key == "document_end" || p.Key == "document_start")
}

func proposal(w Window, p protocol.ComputerStep) (Review, bool) {
	r := Review{App: w.Name, Op: p.Op}
	if r.App == "" {
		r.App = w.App
	}
	item := func(id int) bool {
		if id <= 0 || id > len(w.Items) || w.Items[id-1].ID != id {
			return false
		}
		it := w.Items[id-1]
		if it.Role == "AXMenuItem" && it.NativeSelect {
			return p.Op == "click" && it.paneMenu() && w.App == "com.apple.systempreferences" && !w.Dialog && !w.NoPreview
		}
		return true
	}
	if p.VisibleText != "" || p.Pages < 0 || p.Pages > 4 || p.Pages != 0 && p.Op != "scroll_down" && p.Op != "scroll_up" {
		return r, false
	}
	if p.Reset && !Annotation(p.Op) {
		return r, false
	}
	if !validColor(p.Color) || !validColor(p.Background) || !Annotation(p.Op) && (p.Color != "" || p.Background != "") {
		return r, false
	}
	if p.Op != "replace" && p.Op != "select_text" && p.Old != "" || p.Op != "type" && p.Op != "replace" && p.Op != "note" && p.Text != "" || p.Op != "key" && p.Key != "" || p.Op != "drag" && p.To != 0 {
		return r, false
	}
	switch p.Op {
	case "select_text":
		_, ok := TextSpan(w, p)
		r.Detail = p.Old
		return r, ok
	case "type", "replace":
		if !validText(p.Text) {
			return r, false
		}
		for _, it := range w.Items {
			if it.Focused && (p.Target == 0 || it.ID == p.Target) && (it.Role == "AXTextField" || it.Role == "AXTextArea" || it.Role == "AXComboBox" || it.Role == "AXSpinButton") {
				if it.keyboardReady(w) {
					r.Detail = p.Text
					return r, p.Op == "type" && protocol.TextUnits(it.keyboardLine+p.Text) <= 1024
				}
				if it.Truncated || it.ReadOnly {
					return r, false
				}
				r.Detail = p.Text
				if it.Role == "AXSpinButton" {
					return r, p.Op == "replace" && !it.InsertOnly && sameDecimal(p.Old, it.Value) && decimal.MatchString(p.Text)
				}
				if p.Op == "replace" {
					if it.InsertOnly || !validText(p.Old) || !uniqueMatch(it.Value, p.Old) {
						return r, false
					}
					r.Detail = strings.Replace(it.Value, p.Old, p.Text, 1)
					if strings.Contains(it.Value, "\n") {
						return r, it.Role == "AXTextArea" && it.RangeEditable && p.Old != p.Text && protocol.ValidEditorDocument(it.Value) && protocol.ValidEditorDocument(r.Detail)
					}
					return r, validText(r.Detail)
				}
				return r, it.Value == ""
			}
		}
		return r, false
	case "key":
		if p.Key == "address_bar" && (!protocol.BrowserApp(w.App) || w.Dialog || w.NoPreview) {
			return r, false
		}
		if documentKey(p) && focusedField(w).Role != "AXTextArea" {
			return r, false
		}
		r.Detail = strings.Join(keys[p.Key], " + ")
		return r, p.Target == 0 && r.Detail != ""
	case "snapshot", "record":
		r.Detail = "Downloads"
		return r, p.Target == 0
	case "clear":
		return r, p.Target == 0
	case "note":
		return r, item(p.Target) && validText(p.Text)
	case "arrow", "circle", "highlight", "double_click", "right_click", "click", "scroll_down", "scroll_up", "drag":
		if !item(p.Target) {
			return r, false
		}
		r.Detail = w.Items[p.Target-1].Label
		if p.Pages > 1 {
			r.Detail += " ×" + strconv.Itoa(p.Pages)
		}
		if p.Op == "drag" {
			if !item(p.To) || p.To == p.Target {
				return r, false
			}
			r.Detail += " → " + w.Items[p.To-1].Label
		}
		return r, true
	}
	return r, false
}

// Button and Return approvals can act on a prior selection. Show the
// selected row locally even when a search projected only the button.
// Multiple columns of the same row often report selected independently.
func selectionContext(items []Item) string {
	var first Item
	multiple := false
	for _, it := range items {
		if !it.Selected || !validText(it.Label) {
			continue
		}
		switch it.Role {
		case "AXRow", "AXCell", "AXListItem", "list item", "table cell", "table row":
		default:
			continue
		}
		if first.Label == "" {
			first = it
			continue
		}
		if first.Y == it.Y && first.H == it.H && it.Role == first.Role && (it.Role == "table cell" || it.Role == "AXCell") {
			if it.X < first.X {
				first = it
			}
			continue
		}
		multiple = true
	}
	if multiple {
		return first.Label + " …"
	}
	return first.Label
}

// A document can switch without a new window number or new controls.
// A title change invalidates approval, but by itself cannot prove a result.
func sameSurface(a, b Window) bool {
	return a.ID == b.ID && a.App == b.App && a.Name == b.Name && a.Title == b.Title && a.NoPreview == b.NoPreview && a.Dialog == b.Dialog
}

func same(a, b Window) bool {
	if (a.Edited == nil) != (b.Edited == nil) || a.Edited != nil && *a.Edited != *b.Edited {
		return false
	}
	return a.ID == b.ID && a.App == b.App && a.Dialog == b.Dialog && a.X == b.X && a.Y == b.Y && a.W == b.W && a.H == b.H && slices.Equal(a.Items, b.Items)
}

// A fast accessibility tree may settle well before the normal readback.
// Only use two identical changed views in the original window. Keep the
// full delay for edits, slow trees, animations and window transitions.
func (s *Session) readback(ctx context.Context, before Window, fast, unstable bool) (Window, error) {
	settle := 180 * time.Millisecond
	if unstable {
		// A recent capture raced a redraw on this same window. Delay
		// only the next navigation readbacks, never cancellation or review.
		fast, settle = false, 650*time.Millisecond
	}
	deadline := time.Now().Add(settle)
	read := func(delay time.Duration) (Window, error) {
		select {
		case <-ctx.Done():
			return Window{}, ctx.Err()
		case <-time.After(delay):
			if err := ctx.Err(); err != nil {
				return Window{}, err
			}
			return s.Driver.Read(ctx)
		}
	}
	if fast {
		first, err := read(settle / 4)
		if err == nil && first.App == before.App && first.ID == before.ID &&
			len(first.Items) > 0 && !same(before, first) && time.Until(deadline) > settle/4 {
			second, err := read(settle / 4)
			if err == nil && same(first, second) {
				return second, nil
			}
		}
	}
	return read(time.Until(deadline))
}

// Match a binary control in the unfiltered observations. A changed ID
// is harmless. Do not attribute a value from another row or a new dialog.
func switchChange(before, after Window, button Item) string {
	if !toggleControl(button) || button.Label == "" || button.VisualOnly || button.W <= 0 || button.H <= 0 ||
		!sameSurface(before, after) || before.NoPreview {
		return ""
	}
	state := func(w Window) string {
		var found *Item
		for i, it := range w.Items {
			if !toggleControl(it) || !strings.EqualFold(it.Label, button.Label) {
				continue
			}
			if found != nil || it.Role != button.Role || it.Label != button.Label || it.VisualOnly || it.Truncated ||
				it.X != button.X || it.Y != button.Y || it.W != button.W || it.H != button.H {
				return ""
			}
			found = &w.Items[i]
		}
		if found == nil {
			return ""
		}
		return found.Value
	}
	if state(before) != button.Value {
		return ""
	}
	next := state(after)
	if button.Value == "off" && next == "on" {
		return protocol.SwitchOn
	}
	if button.Value == "on" && next == "off" {
		return protocol.SwitchOff
	}
	return ""
}

// An item can become selected before its detail pane finishes loading.
// Compare visible identity, not the ordinal assigned by either tree.
func newSelection(before, after Window) bool {
	if before.NoPreview || !sameSurface(before, after) {
		return false
	}
	for _, it := range after.Items {
		if it.Selected && !slices.ContainsFunc(before.Items, func(old Item) bool {
			return old.Selected && old.Role == it.Role && old.Label == it.Label &&
				old.X == it.X && old.Y == it.Y && old.W == it.W && old.H == it.H
		}) {
			return true
		}
	}
	return false
}

// Some toolkits move a border by one logical pixel when a document
// becomes dirty. Require the opposite edge to stay fixed. This tolerance
// applies only to readback and never to the pre-dispatch comparison.
func anchored(a, length, b, size int) bool {
	return length-size >= -1 && length-size <= 1 && (a == b || a+length == b+size)
}

func sameFieldBounds(before, after Item) bool {
	// A newly filled empty paragraph may wrap. Keep its top edge and
	// width fixed and accept only whole additional lines on readback.
	if before.InsertOnly && before.Value == "" && before.Role == "AXTextArea" &&
		before.X == after.X && before.Y == after.Y && before.W == after.W && before.H > 0 &&
		after.H%before.H == 0 && after.H/before.H >= 2 && after.H/before.H <= 3 {
		return true
	}
	return anchored(after.X, after.W, before.X, before.W) && anchored(after.Y, after.H, before.Y, before.H)
}

// A matching string in a different field is not proof of an edit. IDs
// are local to a projection and can change on the unfiltered readback.
func verifiedEdit(before, after Window, target int, value string) bool {
	var field Item
	for _, it := range before.Items {
		if it.Focused && (target == 0 || it.ID == target) {
			if field.Focused {
				return false
			}
			field = it
		}
	}
	if !field.Focused || field.Truncated || field.ReadOnly {
		return false
	}
	match := false
	for _, it := range after.Items {
		if !it.Focused {
			continue
		}
		if match || it.Role != field.Role || it.AddressBar != field.AddressBar || it.Label != field.Label || it.InsertOnly != field.InsertOnly ||
			!sameFieldBounds(field, it) ||
			it.Truncated || (it.Value != value && (it.Role != "AXSpinButton" || !sameDecimal(it.Value, value))) {
			return false
		}
		match = true
	}
	return match
}

// Keep the same projection for the decision and both preflight reads. The
// driver always receives the exact item numbering presented to the model.
func project(w Window, query string) Window {
	if query == "" {
		w.Items = visibleItems(w.Items)
		return w
	}
	needle := searchLabel(query)
	items := make([]Item, 0, 64)
	for _, it := range w.Items {
		if needle != "" && strings.Contains(searchLabel(it.Label), needle) || strings.Contains(strings.ToLower(it.Label), strings.ToLower(query)) {
			it.ID = len(items) + 1
			items = append(items, it)
			if len(items) == 64 {
				break
			}
		}
	}
	w.Items = items
	return w
}

func (s *Session) Step(parent context.Context, p protocol.ComputerStep) (out Result) {
	clock := stepClock{start: time.Now()}
	defer clock.finish(&out)
	if p.Op == protocol.PauseComputer {
		if p != (protocol.ComputerStep{Op: protocol.PauseComputer}) {
			return Result{Status: "invalid_step"}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.ctx == nil {
			return Result{Status: "inactive"}
		}
		s.stop()
		return Result{Status: "paused"}
	}
	if p.Ink != nil && !p.InkOnly() {
		return Result{Status: "invalid_step: mixed drawing and input"}
	}
	caption := p.CaptionMark()
	if p.VisibleText != "" && (!caption || !validCaption(p.VisibleText)) {
		return Result{Status: "invalid_step: visible_text is only for a mark without a target ID"}
	}
	if p.Op == "stop" {
		s.Stop()
		return Result{Status: "stopped"}
	}
	// A queued observation belongs to the session in which it arrived.
	session := s.current()
	if s.Composing() {
		return Result{Status: "interrupted"}
	}
	if session == nil {
		return Result{Status: "off: start Computer use in Orb Settings or press Option+Shift+Space"}
	}
	s.lane.Lock()
	defer s.lane.Unlock()
	if p.Op == "ink" {
		return s.draw(parent, session, p, &clock)
	}
	if p.Op == "observe" || p.Op == "prime" {
		s.discardPreview(parent, session, "")
	}
	epoch := s.revision()
	s.mu.Lock()
	if s.ctx != session || parent.Err() != nil {
		s.mu.Unlock()
		return Result{Status: "interrupted"}
	}
	prime := p.Op == "prime"
	if prime {
		if !s.live {
			s.mu.Unlock()
			return Result{Status: "inactive"}
		}
		p = protocol.ComputerStep{Op: "observe"}
	}
	if p.Op != "observe" && p.Op != "open_app" && (epoch != s.frameRevision || s.board.frame != "" && s.board.frame == s.frame) {
		s.frame = ""
		s.mu.Unlock()
		return Result{Status: "screen_changed: observe again"}
	}
	if p.Op == "clear" || p.Reset || !Annotation(p.Op) && p.Op != "observe" {
		s.board = board{}
	}
	query := s.query
	var nextEdit, undoEdit, priorEdit editLocation
	searchScope := s.searchScope
	s.searchScope = ""
	previous, token, cached, sampled := s.window, s.frame, s.cached, s.sampled
	keyboardPending := s.keyboardPending && token != "" && epoch == s.frameRevision && !s.InputChanged()
	s.keyboardPending = false
	cachedInput := s.sampledInput
	lease := s.sharingLease()
	unstableUntil := s.unstableUntil
	unstable := p.Op == "key" && protocol.NavigationKey(p.Key) && lease%2 == 1 && lease == s.unstableLease
	pictured, icons, proof := s.picturedLease, s.picturedIcons, s.picture
	issued := s.previewLease == lease || pictured == lease
	s.picture = pictureProof{}
	s.picturedLease, s.picturedIcons = 0, 0
	s.frame = ""
	s.query = ""
	s.cached = Window{}
	s.sampled = time.Time{}
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(parent, 21*time.Second)
	defer cancel()
	detach := context.AfterFunc(session, cancel)
	defer detach()
	interrupted := func() bool { return ctx.Err() != nil || session.Err() != nil }
	// A pre-dispatch miss can retire a frame before Return. Retain only
	// evidence of the verified edit across a bound read of the same field,
	// never the skipped command or its one-shot approval.
	skipped := func(fresh Window, reason string) Result {
		if p.Op == "key" && p.Key == "return" && p.ReviewScope != "" &&
			searchScope == p.ReviewScope && sameSearchTarget(previous, fresh) {
			s.mu.Lock()
			if s.ctx == session && !interrupted() {
				s.searchScope = searchScope
			}
			s.mu.Unlock()
		}
		return skippedStep(fresh, reason)
	}
	if interrupted() {
		return Result{Status: "interrupted"}
	}
	if p.Op == "open_app" {
		if p != (protocol.ComputerStep{Op: "open_app", Query: p.Query, ReviewScope: p.ReviewScope}) {
			return Result{Status: "invalid_step"}
		}
		return s.openApp(ctx, session, epoch, lease, p.Query, p.ReviewScope, &clock)
	}
	var w Window
	var err error
	var target FocusTarget
	if p.ExpectedSurface != 0 && (p.ExpectedApp == "" || p.Op != "observe") {
		return Result{Status: "invalid_step"}
	}
	if p.Op == "observe" && p.ExpectedApp == "" {
		var status string
		target, status = s.focusForObservation(ctx, session, epoch, lease, prime, &clock)
		if status != "" {
			return Result{Status: status}
		}
	}
	// A focus review establishes its own input baseline. Capture the
	// generation for the fresh observation only after it has settled.
	input := s.inputGeneration()
	pointer := s.pointerGeneration()
	if p.ExpectedApp != "" && p.Op != "observe" {
		return Result{Status: "invalid_step"}
	}
	// A just-opened window can disappear briefly again between the first
	// successful observation and preflight. Only retry reads of the bound
	// app. The normal frame and full control comparison still follow.
	expected := p.ExpectedApp
	if token != "" && p.Frame == token && canRefresh(p.Op, previous) && s.ForegroundApp != nil {
		expected = previous.App
	}
	if expected != "" {
		var failed Result
		w, failed = s.readExpected(ctx, expected, input, epoch)
		if failed.Status != "" {
			s.mu.Lock()
			if s.ctx == session {
				s.edit = editLocation{}
			}
			s.mu.Unlock()
			return failed
		}
		sampled = time.Now()
	} else if target.ID == 0 && p.Op == "observe" && cachedInput == input && time.Since(sampled) < 600*time.Millisecond &&
		(s.Front == nil || s.Front(ctx, cached) && input == s.inputGeneration()) {
		w = cached
	} else {
		w, err = s.Driver.Read(ctx)
		sampled = time.Now()
	}
	if target.ID != 0 && (err != nil || !target.matches(w) || input != s.inputGeneration() || s.revision() != epoch || target.Front != target.PID && s.InputChanged()) {
		return Result{Status: focusChanged}
	}
	// Invalidate even on failed observations and stale action requests.
	s.mu.Lock()
	if s.ctx == session && (err != nil || !s.edit.visible(previous, w, lease)) {
		s.edit = editLocation{}
	}
	canContinue := s.edit.partial && s.ctx == session
	s.mu.Unlock()
	// A new request may refer to a prior target, never a prior frame.
	// Reject a sibling window before exposing controls or issuing a frame.
	if p.ExpectedSurface != 0 && p.ExpectedSurface != w.ID {
		return Result{Status: "window_not_ready: bound window changed"}
	}
	if p.ContinueUndo && (p.Op != "key" || p.Key != "undo" || !canContinue) {
		return Result{Status: "undo_unverified: stop and check the editor"}
	}
	if errors.Is(err, ErrOwnWindow) {
		return Result{Status: "own_window: Orb has focus. No other app was inspected. Window overlap is unknown."}
	}
	if err != nil || w.ID == 0 || len(w.Items) == 0 {
		return Result{Status: "no_accessible_window: the foreground app returned no usable window controls"}
	}
	if p.Op == "observe" {
		query = strings.TrimSpace(p.Query)
		if query != "" && (!validText(query) || utf8.RuneCountInString(query) > 72) {
			return Result{Status: "invalid_step: invalid search"}
		}
	} else if p.Query != "" {
		return Result{Status: "invalid_step: query only applies to observe"}
	}
	full := w
	// A changed app or real intervention must not be downgraded to a
	// recoverable lookup miss, even when the old query now returns nothing.
	if p.Op != "observe" && token != "" && p.Frame == token && !Annotation(p.Op) {
		if previous.App != full.App {
			return unexpectedApp()
		}
		if s.InputChanged() {
			return Result{Status: focusChanged, Diagnostic: "manual_input"}
		}
	}
	w = project(w, query)
	if len(w.Items) == 0 {
		if p.Op != "observe" && token != "" && p.Frame == token && s.staleControls(p.Op, previous, full, epoch, lease) {
			return skipped(full, "no_match")
		}
		miss := Result{Diagnostic: "no_match", Total: len(full.Items), App: full.App, Status: "screen_changed: no accessible match. This does not establish absence or failure. Try another label or observe without query."}
		if p.Op == "observe" {
			miss.Surface, miss.Dialog = full.ID, full.Dialog
		}
		return miss
	}
	status := "observed"
	var diagnostic, styleBefore string
	if p.Op != "observe" {
		// A mark has no physical input. It can survive unrelated layout
		// changes outside the issued controls, but never a changed focus,
		// title, search result or window. Browser input can tolerate a
		// distant static label changing while its target remains stable.
		// Native pane navigation is bound to a row or menu command.
		var pane Item
		if p.Op == "click" && p.Target > 0 && p.Target <= len(w.Items) && w.App == "com.apple.systempreferences" {
			it := w.Items[p.Target-1]
			if it.paneTarget() {
				pane = it
			}
		}
		matches := func(a, b Window) bool {
			if pane.NativeSelect && sameSidebar(a, b) {
				projected := project(a, query)
				return len(projected.Items) >= p.Target && projected.Items[p.Target-1] == pane
			}
			if Annotation(p.Op) && !same(a, b) {
				return matchesPreview(a, b, query)
			}
			return sameSurface(a, b) && same(a, b) || stableBrowserTarget(a, b, p, query)
		}
		if (p.Op == "record" || p.Op == "snapshot") && (previous.NoPreview || full.NoPreview) {
			return Result{Status: "capture_unavailable: protected or unsupported window"}
		}
		if token == "" || p.Frame != token || !matches(previous, full) {
			reason := changedReason(previous, full)
			if token == "" || p.Frame != token {
				reason = "invalid_frame"
			} else if s.staleControls(p.Op, previous, full, epoch, lease) {
				return skipped(full, reason)
			} else if pointerAction(p.Op) && s.approvedPointer.Load() != s.pointerGeneration() {
				return Result{Diagnostic: "manual_input", Status: focusChanged}
			}
			// This change did not qualify for same-window recovery. Keep it
			// distinct from the old generic browser redraw response.
			return Result{App: full.App, Diagnostic: reason, Status: "screen_changed: observation invalidated"}
		}
		// The document shortcut belongs to the document window.
		// Explicit buttons in a dialog still follow ordinary review.
		if full.Dialog && p.Op == "key" && p.Key == "save" {
			return Result{Status: "invalid_step: document Save unavailable in a dialog. No input sent."}
		}
		if p.Op == "key" && p.Key == "return" && needsVerifiedLine(full) &&
			(!keyboardPending || !focusedField(full).keyboardReady(full)) {
			return Result{Status: "submission_unverified: no verified pending input at the current caret. No key sent."}
		}
		if p.Op == "clear" {
			p.Reset = false
		}
		if p.Op == "type" || p.Op == "replace" || p.Op == "select_text" {
			if p.Op != "select_text" && !validText(p.Text) {
				return Result{Status: "invalid_step: text requires one nonempty line of at most 120 characters without control characters. No text entered."}
			}
			// Keyboard input is delivered to the actual focus. A filtered
			// search must not hide a second focus from this check.
			focused := 0
			for _, it := range full.Items {
				if it.Focused {
					focused++
				}
			}
			if focused != 1 {
				return Result{Status: "invalid_step: a unique focused field could not be established. No text entered."}
			}
		}
		// These chords can have a different effect outside a document.
		// Check unfiltered focus too, including after a label search.
		if documentKey(p) && focusedField(full).Role != "AXTextArea" {
			return Result{Status: "invalid_step: document navigation requires one focused text area. No input sent."}
		}
		// A grid ID identifies only the parent. A click requires one
		// visible cell label from the same shared frame.
		var cell Item
		if (p.Op == "click" || p.Op == "double_click") && p.Target > 0 && p.Target <= len(w.Items) && focusedGrid(w.Items[p.Target-1]) {
			if p.Op != "click" || !cellToken(p.Text) || pictured%2 == 0 || pictured != lease || s.Sharing() != lease {
				return Result{Status: "invalid_step: clicking a focused grid requires a unique cell label and a current shared picture"}
			}
			var located bool
			cell, located = proof.locate(ctx, full, w.Items[p.Target-1], p.Text)
			if !located || interrupted() || s.Sharing() != lease {
				return Result{Status: "target_unverified: cannot verify the visible cell. No input sent."}
			}
			p.Text = ""
		}
		// Never add a recognized rectangle to the issued items. Only the
		// local drawing call gets a one-item view, with no reusable ID.
		dispatch := w
		if caption {
			if pictured%2 == 0 || pictured != lease || s.Sharing() != lease || full.NoPreview ||
				s.Front != nil && !s.Front(ctx, full) {
				return Result{Status: "screen_changed: marking visible text requires a current shared picture"}
			}
			proof.recheckInk = func(c context.Context) bool {
				if c.Err() != nil || interrupted() || s.Sharing() != lease || s.Front != nil && !s.Front(c, full) {
					return false
				}
				fresh, err := s.Driver.Read(c)
				return err == nil && !fresh.NoPreview && matches(full, fresh) && s.Sharing() == lease
			}
			size, words := proof.words(ctx, full)
			box, found := matchCaption(full, size, words, p.VisibleText)
			if !found || interrupted() || s.Sharing() != lease {
				return Result{Status: "caption_unverified: no unique visible caption verified. No mark drawn."}
			}
			dispatch.Items = []Item{box}
			p.Target, p.VisibleText = 1, ""
		}
		review, ok := proposal(dispatch, p)
		if !ok {
			if p.Op == "select_text" {
				return Result{Status: "invalid_step: select_text requires a unique exact old substring on one line in the focused range_editable text area. No input sent."}
			}
			if p.Op == "key" {
				return Result{Status: "invalid_step: a keyboard operation requires a supported key and no target. No key sent."}
			}
			if p.Op != "replace" && p.Op != "type" {
				return Result{Status: "invalid_step: invalid operation or target. No input sent."}
			}
			return invalidEdit(w, p)
		}
		// A location is not a semantic label. Such controls require a
		// successful preview of this exact frame on the same sharing lease.
		var required uint64
		for _, id := range []int{p.Target, p.To} {
			if !caption && id > 0 && id <= len(w.Items) && w.Items[id-1].VisualOnly {
				required |= 1 << uint(id-1)
			}
		}
		visual := required != 0 || cell.ID != 0 || caption
		if visual && (icons&required != required || pictured%2 == 0 || pictured != lease || s.Sharing() != lease) {
			return Result{Status: "screen_changed: this icon needs a current shared view"}
		}
		var toggle Item
		field := focusedField(full)
		extended := (p.Op == "replace" || p.Op == "select_text" ||
			p.Op == "click" && toggleControl(w.Items[p.Target-1]) && field.SelectedText != "") &&
			(protocol.TextUnits(field.Value) > 120 || p.Op == "replace" && protocol.TextUnits(review.Detail) > 120)
		if extended && (!issued || !sharedDocument(full, field, lease) || s.Sharing() != lease) {
			return Result{Status: "invalid_step: editing a larger document needs a current shared view of the entire focused editor"}
		}
		physical := !Annotation(p.Op)
		if physical {
			button := p.Op == "click" && (w.Items[p.Target-1].Role == "AXButton" || w.Items[p.Target-1].Role == "button")
			if p.Op == "click" && toggleControl(w.Items[p.Target-1]) {
				if text := focusedField(full).SelectedText; text != "" {
					if _, ok := TextSpan(full, protocol.ComputerStep{Op: "select_text", Old: text}); !ok {
						return Result{Status: "selection_unverified: cannot identify the selected text"}
					}
					toggle = w.Items[p.Target-1]
					if toggle.Value != "on" && toggle.Value != "off" {
						return Result{Status: "toggle_unverified: cannot determine current switch state"}
					}
					review.Detail += " · " + text
				}
			} else if button || p.Op == "key" && p.Key == "return" {
				if selection := selectionContext(full.Items); selection != "" {
					review.Detail += " · " + selection
				}
			}
			display := review
			if field.keyboardReady(full) {
				switch {
				case p.Op == "type":
					display.Detail = field.keyboardLine + p.Text
				case p.Op == "key" && p.Key == "return":
					display.Detail += " · " + field.keyboardLine
				}
			}
			display.Navigation = navigationReview(full, p, pane, review.Detail, searchScope != "" && searchScope == p.ReviewScope)
			display.Scope, display.Bundle = p.ReviewScope, full.App
			display.Browse = !visual && browserReview(full, w, p, review.Detail, searchScope, display.Navigation)
			if cell.ID != 0 {
				display.Detail += " · " + cell.Label
			}
			if p.Op == "click" {
				it := w.Items[p.Target-1]
				var beside string
				switch it.Role {
				case "AXPopUpButton":
					beside = adjacentLabel(w.Items, it)
				case "button", "AXButton":
					beside = buttonRowLabel(w.Items, it)
				}
				if beside != "" {
					display.Detail += " · " + beside
				}
			}
			if it, ok := TextSpan(w, p); ok && p.Op == "replace" {
				display.Detail = changeLabel(it, p)
				p = narrowReplacement(it, p, review.Detail)
			} else if p.Op == "replace" {
				for _, it := range w.Items {
					if it.Focused && it.Role == "AXSpinButton" {
						display.Detail = it.Label + " · " + it.Value + " → " + review.Detail
					}
				}
			}
			approved := !interrupted() && s.requestReview(ctx, session, display, &clock)
			if interrupted() {
				return Result{Status: "interrupted"}
			}
			if !approved {
				return Result{Status: "declined_or_expired: local approval was not granted. No input sent."}
			}
			defer s.endActivity()
			if status := s.guardActivity(ctx, p.Op); status != "" {
				return Result{Diagnostic: "manual_input", Status: status}
			}
			if status := s.waitForInput(ctx); status != "" {
				return Result{Diagnostic: "manual_input", Status: status}
			}
		}
		// Revalidate after review or a provisional speech hold. Never queue
		// physical input behind an unresolved interruption.
		fast := toggle.ID == 0 && p.Op != "type" && p.Op != "replace" && p.Op != "select_text"
		for revalidate := physical || visual; ; revalidate = true {
			if revalidate {
				// An unlabeled icon can change without changing its role, ID
				// or bounds. Verify its actual picture after every hold too.
				if visual {
					if s.Sharing() != lease || interrupted() || s.Front != nil && !s.Front(ctx, full) {
						return Result{Status: "user_takeover_or_screen_changed: stop"}
					}
					// Recheck protected controls before taking another local
					// picture. The full preflight below still runs after it.
					fresh, err := s.Driver.Read(ctx)
					if err != nil || !matches(full, fresh) || s.Sharing() != lease {
						return Result{Status: "user_takeover_or_screen_changed: stop"}
					}
					if data, _ := proof.check(ctx, full); len(data) == 0 {
						return Result{Status: focusChanged, Diagnostic: "target_changed"}
					}
				}
				start := time.Now()
				var fresh Window
				var err error
				if expected != "" && !visual && !extended {
					var failed Result
					fresh, failed = s.readExpected(ctx, expected, s.approvedInput.Load(), epoch)
					if failed.Status != "" {
						return failed
					}
				} else {
					fresh, err = s.Driver.Read(ctx)
				}
				fast = fast && time.Since(start) < 25*time.Millisecond
				if err != nil || !matches(full, fresh) {
					reason := changedReason(full, fresh)
					if s.InputChanged() {
						reason = "manual_input"
					} else if err != nil {
						reason = "read_failed"
					} else if fresh.App != "" && full.App != fresh.App {
						return unexpectedApp()
					} else if physical && !visual && !extended && !interrupted() && s.staleControls(p.Op, full, fresh, epoch, lease) {
						return skipped(fresh, reason)
					}
					return Result{Diagnostic: reason, Status: "user_takeover_or_screen_changed: stop"}
				}
			}
			again, err := inputgate.BeforeDispatch(ctx)
			if err != nil || interrupted() {
				return Result{Status: "interrupted"}
			}
			if s.revision() != epoch || physical && (s.InputChanged() || lease%2 == 1 && s.Sharing() != lease) {
				reason := "session_changed"
				if s.InputChanged() {
					reason = "manual_input"
				} else if s.revision() != epoch {
					reason = "display_changed"
				}
				return Result{Diagnostic: reason, Status: "user_takeover_or_screen_changed: stop"}
			}
			if (visual || extended) && s.Sharing() != lease {
				return Result{Status: focusChanged, Diagnostic: "session_changed"}
			}
			if p.ContinueUndo {
				s.mu.Lock()
				current := s.ctx == session && s.edit.partial && s.edit.visible(previous, full, s.sharingLease())
				s.mu.Unlock()
				if !current {
					return Result{Status: "undo_unverified: stop and check the editor"}
				}
			}
			if !again {
				break
			}
		}
		if p.Op == "snapshot" || p.Op == "record" {
			if s.Capture == nil {
				return Result{Status: "capture_unavailable"}
			}
			path, err := s.Capture(ctx, full, p.Op == "record")
			if err != nil || interrupted() {
				return Result{Status: "capture_failed: check Downloads before trying again"}
			}
			return Result{Status: "saved: " + path + "; observe again before continuing", App: w.App}
		}
		if p.Op == "note" {
			p.Color = noteInk(p.Color, p.Background)
		}
		if cell.ID != 0 {
			dispatch.Items = slices.Clone(w.Items)
			dispatch.Items[p.Target-1] = cell
		}
		if toggle.ID != 0 && !focusedField(w).Focused {
			// A label search may hide the selection. Keep it available to
			// the local driver at dispatch without changing any target ID.
			field := focusedField(full)
			field.ID = len(w.Items) + 1
			dispatch.Items = append(slices.Clone(w.Items), field)
		}
		if !physical && !caption {
			dispatch = markWindow(w, p.Target, full.Items)
		}
		if p.Op != "key" || p.Key != "save" {
			s.mu.Lock()
			if s.ctx == session {
				if p.Op == "key" && p.Key == "undo" {
					undoEdit = s.edit
				}
				if p.Op == "replace" {
					priorEdit = s.edit
				}
				s.edit = editLocation{}
			}
			s.mu.Unlock()
		}
		if physical {
			s.mu.Lock()
			s.invalidation++
			s.latest = livePicture{}
			s.mu.Unlock()
		}
		clock.DispatchUS = clock.offset()
		if err := s.Driver.Invoke(ctx, dispatch, p); err != nil {
			if !physical {
				return Result{Status: "mark_unconfirmed: no input requested"}
			}
			if errors.Is(err, ErrTargetChanged) && p.Op == "click" && protocol.BrowserApp(full.App) && !interrupted() {
				fresh, failed := s.readExpected(ctx, full.App, s.approvedInput.Load(), epoch)
				if failed.Status != "" {
					return failed
				}
				if s.staleControls(p.Op, full, fresh, epoch, lease) {
					return skipped(fresh, "target_changed")
				}
				return Result{Status: focusChanged, Diagnostic: "target_changed"}
			}
			if (p.Op == "type" || p.Op == "replace") && !interrupted() {
				return s.editFailure(ctx, session, w, Window{}, p, epoch, lease, "delivery_unknown: input dispatch was attempted without a confirmed receipt")
			}
			return Result{Status: "delivery_unknown: input dispatch was attempted without a confirmed receipt"}
		}
		status = "highlighted"
		if p.Op == "clear" {
			status = "cleared"
		}
		if physical {
			status = protocol.InputDelivered
			beforeEdit := w
			if pane.paneTarget() {
				var ready bool
				w, ready = s.readPane(ctx, previous, pane)
				if interrupted() {
					return Result{Status: "interrupted"}
				}
				if !ready {
					return Result{Diagnostic: "pane_pending", Status: "pane_unverified: no further input"}
				}
				diagnostic = "pane_open"
			} else {
				w, err = s.readback(ctx, previous, fast, unstable && time.Now().Before(unstableUntil))
			}
			// The fast path already compares two reads. A slow control
			// walk can finish with a new selection and the old detail
			// pane. Sample once more before issuing IDs for live vision.
			if !pane.paneTarget() && !fast && p.Op == "click" && err == nil && !interrupted() &&
				lease%2 == 1 && s.Sharing() == lease && newSelection(previous, w) {
				w, err = s.Driver.Read(ctx)
			}
			if interrupted() {
				return Result{Status: "interrupted"}
			}
			if err != nil || w.ID == 0 || w.App == "" || w.App != previous.App || len(w.Items) == 0 || (w.ID != previous.ID && (p.Op == "type" || p.Op == "replace")) {
				return Result{Status: "window_changed_after_input: verify before continuing"}
			}
			query = ""
			full = w
			sampled = time.Now()
			w = project(w, query)
			var change string
			if p.Op == "click" && toggle.ID == 0 {
				change = switchChange(previous, full, beforeEdit.Items[p.Target-1])
			}
			if pane.paneTarget() {
				status = protocol.PaneOpened
			} else if toggle.ID != 0 {
				if !switchedSelection(previous, full, toggle) {
					return Result{Status: "toggle_unverified: stop and check formatting on the selection"}
				}
				status = protocol.SelectionSwitched
			} else if change != "" {
				status = change
			} else if p.Op == "click" && selectionStyleChanged(previous, full) {
				styleBefore = focusedField(previous).SelectionStyle
				status = "input_delivered: selection_style is the new format of the same selected text. If correct, leave the formatting controls and proceed with any remaining steps."
			} else if p.Op == "select_text" {
				if !selectionVerified(beforeEdit, full, p) {
					return Result{Status: "selection_unverified: stop and check the selected text"}
				}
				status = "input_delivered: exact text selection verified. Text unchanged. For formatting, keep the selection and use the toolbar. To change the selected text use replace with selected_text as old."
			} else if p.Op == "type" || p.Op == "replace" {
				if !verifiedEdit(beforeEdit, full, p.Target, review.Detail) && !keyboardEcho(beforeEdit, full, p) {
					return s.editFailure(ctx, session, beforeEdit, full, p, epoch, lease, "edit_not_verified: input dispatched but matching text was not observed in the same focused field")
				}
				status = "edit_verified"
				if field, ok := TextSpan(beforeEdit, p); ok && !full.NoPreview {
					nextEdit = rememberEdit(field, p, lease)
				}
			} else if undoEdit.line != 0 {
				var message string
				nextEdit, message = undoEdit.undo(previous, full, lease)
				if message != "" {
					status = message
				} else {
					return Result{Status: "undo_unverified: stop and check the editor"}
				}
			} else if !previous.Dialog && w.Dialog {
				status = protocol.DialogOpened
			} else if previous.Dialog && !w.Dialog {
				status = protocol.DialogClosed
			} else if w.ID != previous.ID {
				status = "input_delivered: new window in same app. Verify using these new items"
			} else if same(full, previous) || stableBrowserTarget(previous, full, p, query) {
				status = "input_delivered but no visible change: accessibility controls unchanged"
				if p.Op == "key" || cell.ID != 0 {
					status = "input_delivered but no visible change in accessibility controls. Rendered content unverified."
				}
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if interrupted() || s.ctx != session {
		return Result{Status: "interrupted"}
	}
	if !prime {
		s.last = time.Now()
	}
	s.query = query
	// Keep the referent on the host. Only issue a new ID when the exact
	// item is still visible in the same window. Never replay an old command.
	if p.Op != "observe" || full.ID != previous.ID || full.App != previous.App {
		s.pointed = Item{}
	}
	if status == "highlighted" && p.Target > 0 && !caption {
		s.pointed = w.Items[p.Target-1]
		s.pointed.ID = 0
	}
	lastPoint := 0
	if s.pointed != (Item{}) {
		for _, it := range w.Items {
			id := it.ID
			it.ID = 0
			if it == s.pointed {
				lastPoint = id
				break
			}
		}
		if lastPoint == 0 {
			s.pointed = Item{}
		}
	}
	if previous.ID != full.ID || previous.App != full.App || s.unstableLease != lease {
		s.unstableUntil, s.unstableLease = time.Time{}, 0
	}
	if s.sharingLease() != lease {
		s.edit = editLocation{}
	} else if nextEdit.line != 0 {
		if status == "edit_verified" {
			nextEdit.mark = priorEdit.afterChange(previous, full, lease)
		}
		s.edit = nextEdit
	} else if !s.edit.visible(previous, full, lease) {
		s.edit = editLocation{}
	} else if p.Op == "key" && p.Key == "save" && s.edit.markerCleared(previous, full) {
		status = protocol.ChangeMarkCleared
		s.edit.mark = editMark{}
	}
	if p.Op == "observe" {
		s.approvedInput.Store(input)
		s.approvedPointer.Store(pointer)
	}
	if status == "edit_verified" && verifiedSearch(previous, full, p) {
		s.searchScope = p.ReviewScope
	}
	if p.Op == "observe" && p.ExpectedApp != "" && !prime && !s.InputChanged() && sameSearchTarget(previous, full) {
		s.searchScope = searchScope
	}
	if s.sharingLease() == lease && !s.InputChanged() {
		s.keyboardPending = status == "edit_verified" && p.Op == "type" && focusedField(full).keyboardReady(full) ||
			p.Op == "observe" && keyboardPending && sameSurface(previous, full) && same(previous, full)
	}
	s.window = full
	s.previewLease = lease
	s.observed = sampled
	s.frameRevision = epoch
	s.frame = rand.Text()[:10]
	items := s.edit.label(fieldHints(iconKeys(w.Items), styleBefore))
	if s.sharingLease() != lease {
		lease = 0
	}
	var observed int
	if status == "edit_verified" {
		observed = observedPrefix(previous, full, p)
	}
	return Result{ObservedBytes: observed, Diagnostic: diagnostic, Sharing: lease%2 == 1, Total: len(full.Items), Status: status, App: w.App, Dialog: w.Dialog, LastPoint: lastPoint, Surface: w.ID, Frame: s.frame, Items: documentView(full, items, lease)}
}
