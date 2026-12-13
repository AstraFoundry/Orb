package domain

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Orb View v1 is the declarative micro-frontend contract (ADR 031,
// docs/plugins/ui-contract.md). A plugin describes UI as a tree of a few
// semantic components; the window draws it with its own design system,
// natively on Home and in pages, and in the web shell inside goals and
// posts. A plugin picks what a thing is (a stat, a list, a primary button)
// and a tone, never a color, a font or a size, so every plugin looks like
// Orb in light and dark and in either language. The tree carries literal
// values: orbd fills in the data before it reaches State.

// ViewNode is one component of a view.
type ViewNode struct {
	// Type is one of ViewTypes.
	Type string `json:"type"`
	// ID names the node within its view, for actions and keyed motion.
	ID string `json:"id,omitempty"`

	// Text is the words of a text, markdown, badge or button; Title and
	// Detail are an item's lines; Label names a stat, progress or control.
	Text   string `json:"text,omitempty"`
	Title  string `json:"title,omitempty"`
	Detail string `json:"detail,omitempty"`
	Label  string `json:"label,omitempty"`
	// Value is a stat's figure, a field's text or a select's option ID.
	Value string `json:"value,omitempty"`
	// Trailing is a short word at an item's end ("3", "2m").
	Trailing string `json:"trailing,omitempty"`
	// Placeholder is a field's hint.
	Placeholder string `json:"placeholder,omitempty"`

	// Style picks a text's level (title, heading, body, caption, mono), a
	// button's weight (primary, secondary, ghost, danger), a stack's or
	// row's gap (tight, related, group) or a time's format (countdown,
	// clock, relative).
	Style string `json:"style,omitempty"`
	// Tone is one of ViewTones; empty is the default ink.
	Tone string `json:"tone,omitempty"`
	// Icon is an icon name from Orb's set ("timer", "git-branch").
	Icon string `json:"icon,omitempty"`
	// Align places a row's children: start, center, end or between.
	Align string `json:"align,omitempty"`
	// Lines caps a text's lines; 0 is no cap.
	Lines int `json:"lines,omitempty"`

	// Progress is 0–1 for a progress bar.
	Progress float64 `json:"progress,omitempty"`
	// Trend marks a stat as rising, falling or flat: up, down, flat.
	Trend string `json:"trend,omitempty"`
	// On is a toggle's state.
	On bool `json:"on,omitempty"`
	// Options are a select's choices.
	Options []ViewOption `json:"options,omitempty"`
	// Until is the moment a time counts to or from.
	Until time.Time `json:"until,omitzero"`
	// Chart is a ChartSpec, as goals and posts use (surface.ChartSpec).
	Chart json.RawMessage `json:"chart,omitempty"`
	// Src is an image as a checked data: URI.
	Src string `json:"src,omitempty"`

	// Action runs when a button, item or control is used. A toggle,
	// select or field adds {"value": …} to its arguments.
	Action *ViewAction `json:"action,omitempty"`

	Children []ViewNode `json:"children,omitempty"`
}

// ViewOption is one choice of a select.
type ViewOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// ViewActionKind is what a view action does.
type ViewActionKind string

const (
	// ActTool calls a tool of the plugin's own connector.
	ActTool ViewActionKind = "tool"
	// ActSay sends Text to Orb as the user's turn, as if typed.
	ActSay ViewActionKind = "say"
	// ActOpen shows a page of the window: Path is "/", "/feed", "/goals/{id}",
	// "/plugins/{id}" or "/x/{plugin}/{view}".
	ActOpen ViewActionKind = "open"
	// ActSet sets one of the plugin's own settings.
	ActSet ViewActionKind = "set"
	// ActRefresh reads the view's data again.
	ActRefresh ViewActionKind = "refresh"
)

// ViewAction is what a control does. orbd checks it against the plugin's
// permissions before running it.
type ViewAction struct {
	Kind  ViewActionKind  `json:"kind"`
	Tool  string          `json:"tool,omitempty"`
	Args  json.RawMessage `json:"args,omitempty"`
	Text  string          `json:"text,omitempty"`
	Path  string          `json:"path,omitempty"`
	Key   string          `json:"key,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
	// Confirm, when set, is asked before the action runs ("Delete all
	// sessions?"); the window shows it with the action's label.
	Confirm string `json:"confirm,omitempty"`
}

// ViewTypes are the components of Orb View v1.
var ViewTypes = []string{
	// Layout.
	"stack", "row", "section", "divider", "spacer",
	// Content.
	"text", "markdown", "icon", "badge", "stat", "progress", "list", "item", "chart", "image", "time",
	// Controls.
	"button", "toggle", "select", "field",
}

// ViewTones are the tones a node may take: semantic, never a color.
var ViewTones = []string{"", "default", "muted", "faint", "accent", "success", "danger", "warning", "info"}

// Limits of one view.
const (
	ViewMaxNodes = 200
	ViewMaxDepth = 8
	ViewMaxText  = 2000 // characters of one text or markdown
	ViewMaxShort = 120  // characters of a label, title, value or badge
)

var (
	viewName  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,47}$`)
	viewPath  = regexp.MustCompile(`^/(?:|feed|goals|triggers|models|plugins|settings)(?:/[A-Za-z0-9._-]{1,80})?$|^/x/[a-z0-9][a-z0-9.-]{0,63}/[a-z0-9][a-z0-9-]{0,47}$`)
	viewStyle = map[string][]string{
		"text":   {"", "title", "heading", "body", "caption", "mono"},
		"button": {"", "primary", "secondary", "ghost", "danger"},
		"stack":  {"", "tight", "related", "group"},
		"row":    {"", "tight", "related", "group"},
		"time":   {"", "countdown", "clock", "relative"},
	}
	viewImage = regexp.MustCompile(`^data:image/(?:png|jpeg|webp|svg\+xml);base64,[A-Za-z0-9+/=]+$`)
)

// ViewProblem is one thing wrong with a view, at a JSON path ("children[2].action").
type ViewProblem struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

func (p ViewProblem) Error() string { return p.Path + ": " + p.Message }

// ValidateView checks a tree against Orb View v1 and returns every
// problem, so a plugin author (Orb included) can fix them in one pass.
// A ChartSpec is checked by the surface package, not here.
func ValidateView(root ViewNode) []ViewProblem {
	v := viewCheck{}
	v.node(root, "", 1)
	if v.count > ViewMaxNodes {
		v.add("", fmt.Sprintf("Keep a view under %d components; this one has %d.", ViewMaxNodes, v.count))
	}
	return v.problems
}

type viewCheck struct {
	problems []ViewProblem
	count    int
}

func (v *viewCheck) add(path, msg string) {
	v.problems = append(v.problems, ViewProblem{Path: strings.TrimPrefix(path, "."), Message: msg})
}

func (v *viewCheck) node(n ViewNode, path string, depth int) {
	v.count++
	at := func(field string) string { return path + "." + field }
	if !slices.Contains(ViewTypes, n.Type) {
		v.add(at("type"), fmt.Sprintf("Use one of the Orb View components, not %q.", n.Type))
		return
	}
	if depth > ViewMaxDepth {
		v.add(path, fmt.Sprintf("Nest components at most %d deep.", ViewMaxDepth))
		return
	}
	if !slices.Contains(ViewTones, n.Tone) {
		v.add(at("tone"), fmt.Sprintf("Use a tone (muted, accent, success, danger, warning, info…), not %q.", n.Tone))
	}
	if styles, ok := viewStyle[n.Type]; ok && !slices.Contains(styles, n.Style) {
		v.add(at("style"), fmt.Sprintf("A %s takes style %s.", n.Type, strings.Join(styles[1:], ", ")))
	} else if !ok && n.Style != "" {
		v.add(at("style"), fmt.Sprintf("A %s takes no style.", n.Type))
	}
	if n.Icon != "" && !viewName.MatchString(n.Icon) {
		v.add(at("icon"), "Name an icon from Orb's set in lowercase with dashes.")
	}
	if n.ID != "" && !viewName.MatchString(n.ID) {
		v.add(at("id"), "Use lowercase letters, digits and dashes for an ID.")
	}
	for field, s := range map[string]string{"title": n.Title, "label": n.Label, "value": n.Value, "trailing": n.Trailing, "placeholder": n.Placeholder} {
		if len([]rune(s)) > ViewMaxShort {
			v.add(at(field), fmt.Sprintf("Keep %s under %d characters.", field, ViewMaxShort))
		}
	}
	if len([]rune(n.Detail)) > ViewMaxText || len([]rune(n.Text)) > ViewMaxText {
		v.add(path, fmt.Sprintf("Keep text under %d characters.", ViewMaxText))
	}
	container := n.Type == "stack" || n.Type == "row" || n.Type == "section" || n.Type == "list"
	if !container && len(n.Children) > 0 {
		v.add(at("children"), fmt.Sprintf("A %s holds no children.", n.Type))
	}
	switch n.Type {
	case "text", "markdown", "badge":
		if strings.TrimSpace(n.Text) == "" {
			v.add(at("text"), "Give it text.")
		}
		if n.Type == "badge" && len([]rune(n.Text)) > 24 {
			v.add(at("text"), "Keep a badge to a word or two.")
		}
	case "section":
		if strings.TrimSpace(n.Title) == "" {
			v.add(at("title"), "Give a section a title.")
		}
	case "list":
		for i, c := range n.Children {
			if c.Type != "item" {
				v.add(fmt.Sprintf("%s.children[%d].type", path, i), "A list holds items only.")
			}
		}
	case "item":
		if strings.TrimSpace(n.Title) == "" {
			v.add(at("title"), "Give an item a title.")
		}
	case "stat":
		if n.Label == "" || n.Value == "" {
			v.add(path, "Give a stat a label and a value.")
		}
		if !slices.Contains([]string{"", "up", "down", "flat"}, n.Trend) {
			v.add(at("trend"), "Use trend up, down or flat.")
		}
	case "progress":
		if n.Progress < 0 || n.Progress > 1 {
			v.add(at("progress"), "Give progress between 0 and 1.")
		}
	case "icon":
		if n.Icon == "" {
			v.add(at("icon"), "Name the icon.")
		}
	case "chart":
		var obj map[string]json.RawMessage
		if json.Unmarshal(n.Chart, &obj) != nil {
			v.add(at("chart"), "Give a ChartSpec object.")
		}
	case "image":
		if !viewImage.MatchString(n.Src) {
			v.add(at("src"), "Give an image as a base64 data: URI of PNG, JPEG, WebP or SVG.")
		}
	case "time":
		if n.Until.IsZero() {
			v.add(at("until"), "Give the moment the time counts to or from.")
		}
	case "button":
		if n.Text == "" && n.Icon == "" {
			v.add(at("text"), "Give a button words or an icon.")
		}
		if n.Action == nil {
			v.add(at("action"), "Give a button an action.")
		}
	case "toggle", "field":
		if n.Label == "" && n.Placeholder == "" {
			v.add(at("label"), fmt.Sprintf("Label the %s.", n.Type))
		}
		if n.Action == nil {
			v.add(at("action"), fmt.Sprintf("Give the %s an action.", n.Type))
		}
	case "select":
		if len(n.Options) < 2 {
			v.add(at("options"), "Give a select at least two options.")
		}
		if n.Action == nil {
			v.add(at("action"), "Give the select an action.")
		}
	}
	if n.Action != nil {
		v.action(*n.Action, at("action"))
	}
	for i, c := range n.Children {
		v.node(c, fmt.Sprintf("%s.children[%d]", path, i), depth+1)
	}
}

func (v *viewCheck) action(a ViewAction, path string) {
	switch a.Kind {
	case ActTool:
		if !viewName.MatchString(strings.ReplaceAll(a.Tool, "_", "-")) {
			v.add(path+".tool", "Name one of the plugin's own tools.")
		}
		if len(a.Args) > 0 {
			var obj map[string]json.RawMessage
			if json.Unmarshal(a.Args, &obj) != nil {
				v.add(path+".args", "Give tool arguments as a JSON object.")
			}
		}
	case ActSay:
		if t := strings.TrimSpace(a.Text); t == "" || len([]rune(t)) > 500 {
			v.add(path+".text", "Give what to say to Orb, under 500 characters.")
		}
	case ActOpen:
		if !viewPath.MatchString(a.Path) {
			v.add(path+".path", "Open a page of Orb's window: /, /feed, /goals, /plugins/{id} or /x/{plugin}/{view}.")
		}
	case ActSet:
		if !viewName.MatchString(strings.ReplaceAll(a.Key, "_", "-")) {
			v.add(path+".key", "Name one of the plugin's own settings.")
		}
	case ActRefresh:
	default:
		v.add(path+".kind", fmt.Sprintf("Use action tool, say, open, set or refresh, not %q.", a.Kind))
	}
	if len([]rune(a.Confirm)) > ViewMaxShort {
		v.add(path+".confirm", fmt.Sprintf("Keep a confirmation under %d characters.", ViewMaxShort))
	}
}
