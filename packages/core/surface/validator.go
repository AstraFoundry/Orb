package surface

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"orb.local/core/domain"
	"orb.local/core/jsonschema"
)

type Issue struct {
	Line    int    `json:"line,omitempty"`
	BlockID string `json:"blockId,omitempty"`
	Message string `json:"message"`
}

type ValidateOptions struct {
	EvidenceExists func(domain.EvidenceRef) bool
	AssetExists    func(relPath string) bool
	// ReadAsset enables scanning dynamic HTML as part of orb-check.
	ReadAsset func(relPath string) ([]byte, error)
	// Widgets resolves a plugin widget block (ui-contract §4). Without it,
	// a widget is refused.
	Widgets WidgetCatalog
}

// WidgetCatalog is the running plugins' widget blocks. Widget returns the
// block's title and the JSON Schema of its props.
type WidgetCatalog interface {
	Widget(plugin, name string) (title string, props json.RawMessage, ok bool)
}

var attributes = map[string]string{
	"goal": "version id status status-detail", "post": "version id topic goal kind rank",
	"headline": "", "why": "", "takeaways": "", "section": "title",
	"p": "", "ul": "", "ol": "", "li": "", "table": "", "tr": "", "th": "", "td": "",
	"codeblock": "lang", "mermaid": "", "chart": "",
	"diff": "src branch added removed files worktree", "img": "src alt",
	"dynamic": "src title", "widget": "plugin name", "alert": "type", "details": "summary open",
	"steps": "", "step": "title", "ask": "recommend", "option": "value",
	"evidence": "goal session seq files", "ref": "goal session seq files",
	"b": "", "i": "", "u": "", "s": "", "code": "", "a": "href", "br": "",
}

var blockID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")
var kebabID = regexp.MustCompile("^[a-z0-9]+(-[a-z0-9]+)*$")

func Validate(doc Document, opts ValidateOptions) []Issue {
	issues := make([]Issue, 0)
	root := Block{Tag: string(doc.Kind), Attrs: doc.Attrs, Children: doc.Blocks, Line: 1}
	issue := func(block Block, message string) {
		issues = append(issues, Issue{Line: block.Line, BlockID: block.ID, Message: message})
	}
	if doc.Kind != Goal && doc.Kind != Post {
		issue(root, "Use a goal or post root.")
		return issues
	}
	checkAttributes(root, issue)
	if version := root.Attrs["version"]; version != "" && version != "1" {
		issue(root, "Use LiteXML version 1.")
	}
	if doc.Kind == Goal {
		checkEnum(root, "status", "active needs-you waiting-external completed archived", issue)
	} else {
		checkEnum(root, "kind", "deliverable brief watch idea", issue)
		checkEnum(root, "rank", "blocking speak quiet", issue)
	}
	headlines := 0
	for _, block := range doc.Blocks {
		if block.Tag == "headline" && strings.TrimSpace(block.PlainText()) != "" {
			headlines++
		}
	}
	if headlines != 1 {
		issue(root, "Include one nonempty headline at the root.")
	}
	ids := make(map[string]bool)
	var check func(string, Block)
	check = func(parent string, block Block) {
		checkAttributes(block, issue)
		if block.ID != "" {
			if !blockID.MatchString(block.ID) || ids[block.ID] {
				issue(block, "Use a unique stable block ID.")
			}
			ids[block.ID] = true
		}
		if !allowedChild(parent, block.Tag) {
			issue(block, fmt.Sprintf("Place %s in an allowed container instead of %s.", block.Tag, parent))
		}
		checkContent(doc, block, opts, issue)
		for _, child := range block.Children {
			check(block.Tag, child)
		}
	}
	for _, block := range doc.Blocks {
		check(root.Tag, block)
	}
	return issues
}

func checkAttributes(block Block, issue func(Block, string)) {
	allowed, known := attributes[block.Tag]
	if !known {
		issue(block, fmt.Sprintf("Unknown tag %q. Use the LiteXML vocabulary.", block.Tag))
		return
	}
	keys := make([]string, 0, len(block.Attrs))
	for attr := range block.Attrs {
		keys = append(keys, attr)
	}
	slices.Sort(keys)
	for _, attr := range keys {
		if !slices.Contains(strings.Fields(allowed), attr) {
			issue(block, fmt.Sprintf("Remove unsupported attribute %q from %s.", attr, block.Tag))
		}
	}
}

func checkEnum(block Block, attr, values string, issue func(Block, string)) {
	if value := block.Attrs[attr]; value != "" && !slices.Contains(strings.Fields(values), value) {
		issue(block, fmt.Sprintf("Set %s to one of %s.", attr, values))
	}
}

const inlineTags = "b i u s code a br evidence ref ask"

func allowedChild(parent, child string) bool {
	body := "section p ul ol table codeblock mermaid chart diff img dynamic widget alert details steps ask evidence ref"
	switch parent {
	case "goal", "post":
		return slices.Contains(strings.Fields("headline why takeaways "+body), child)
	case "takeaways", "ul", "ol":
		return child == "li"
	case "table":
		return child == "tr"
	case "tr":
		return child == "th" || child == "td"
	case "steps":
		return child == "step"
	case "ask":
		return child == "option"
	case "headline", "why", "p", "option", "b", "i", "u", "s", "a":
		return slices.Contains(strings.Fields(inlineTags), child) && (parent != "option" || child != "ask")
	case "section", "li", "th", "td", "alert", "details", "step":
		return slices.Contains(strings.Fields(body+" "+inlineTags), child)
	case "evidence":
		return child == "ref"
	default:
		return false
	}
}

func checkContent(doc Document, block Block, opts ValidateOptions, issue func(Block, string)) {
	switch block.Tag {
	case "ask":
		checkAsk(block, issue)
	case "chart":
		if err := validateChart(block.Text); err != nil {
			issue(block, err.Error())
		}
	case "widget":
		checkWidget(block, opts, issue)
	case "mermaid":
		if err := validateMermaid(block.Text); err != nil {
			issue(block, err.Error())
		}
	case "evidence", "ref":
		if block.Tag == "evidence" && block.Attrs["session"] == "" && len(block.Children) != 0 {
			return
		}
		goal := doc.Attrs["goal"]
		if doc.Kind == Goal {
			goal = doc.Attrs["id"]
		}
		ref, err := evidenceRef(block, goal)
		if err != nil {
			issue(block, err.Error())
		} else if opts.EvidenceExists != nil && !opts.EvidenceExists(ref) {
			issue(block, "Evidence does not exist. Use a recorded session and entry range.")
		}
	case "img", "dynamic", "diff":
		checkAsset(block, opts, issue)
	case "a":
		if !validLink(block.Attrs["href"]) {
			issue(block, "Use an HTTP, HTTPS, or internal fragment link.")
		}
	}
}

func checkWidget(block Block, opts ValidateOptions, issue func(Block, string)) {
	pluginName := strings.TrimSpace(block.Attrs["plugin"])
	widgetName := strings.TrimSpace(block.Attrs["name"])
	if pluginName == "" || widgetName == "" {
		issue(block, "Name the plugin and the widget, as plugin=\"focus-timer\" name=\"burndown\".")
		return
	}
	if len(block.Children) > 0 {
		issue(block, "Give a widget a JSON object and no nested tags.")
	}
	body := strings.TrimSpace(block.Text)
	if body == "" {
		body = "{}"
	}
	if !json.Valid([]byte(body)) || body[0] != '{' {
		issue(block, "Give the widget a JSON object of its props.")
		return
	}
	if opts.Widgets == nil {
		issue(block, "Turn on the plugin that provides this widget.")
		return
	}
	_, schema, ok := opts.Widgets.Widget(pluginName, widgetName)
	if !ok {
		issue(block, "Turn on the plugin that provides this widget, or use a widget name it declares.")
		return
	}
	if len(strings.TrimSpace(string(schema))) == 0 {
		return
	}
	for _, problem := range jsonschema.Validate(schema, json.RawMessage(body)) {
		message := problem.Message
		if problem.Hint != "" {
			message += " " + problem.Hint
		}
		issue(block, message)
	}
}

func checkAsk(block Block, issue func(Block, string)) {
	if !kebabID.MatchString(block.ID) || strings.TrimSpace(block.Text) != "" {
		issue(block, "Give each ask a unique kebab-case ID and use option children.")
	}
	values := make(map[string]bool)
	for _, option := range block.Children {
		value := option.Attrs["value"]
		if option.Tag != "option" || value == "" || strings.TrimSpace(value) != value || values[value] || strings.TrimSpace(option.PlainText()) == "" {
			issue(option, "Give each option a distinct nonempty value and label.")
		}
		values[value] = true
		if strings.TrimSpace(option.Tail) != "" {
			issue(option, "Keep ask text inside its options.")
		}
	}
	if len(values) == 0 {
		issue(block, "Include at least one option.")
	}
	if recommendation, exists := block.Attrs["recommend"]; exists && (recommendation == "" || !values[recommendation]) {
		issue(block, "Recommend an existing option value.")
	}
}

func evidenceRef(block Block, goal string) (domain.EvidenceRef, error) {
	if value := block.Attrs["goal"]; value != "" {
		goal = value
	}
	ref := domain.EvidenceRef{SessionID: domain.SessionID(block.Attrs["session"]), GoalID: domain.GoalID(goal)}
	first, last, ranged := strings.Cut(block.Attrs["seq"], "-")
	if !ranged {
		last = first
	}
	var startErr, endErr error
	ref.EntryStart, startErr = strconv.Atoi(first)
	ref.EntryEnd, endErr = strconv.Atoi(last)
	if !ValidEvidenceRef(ref) || startErr != nil || endErr != nil {
		return ref, fmt.Errorf("Use a session and a valid inclusive seq range for evidence.")
	}
	if files := block.Attrs["files"]; files != "" {
		for _, file := range strings.Split(files, ",") {
			if file = strings.TrimSpace(file); file != "" {
				ref.FilePaths = append(ref.FilePaths, file)
			}
		}
	}
	return ref, nil
}

func ValidEvidenceRef(ref domain.EvidenceRef) bool {
	session := string(ref.SessionID)
	return session != "" && strings.TrimSpace(session) == session && ref.EntryStart >= 0 && ref.EntryEnd >= ref.EntryStart
}

// EvidenceRefs returns the parsed pointers from a validated document.
func (doc Document) EvidenceRefs() []domain.EvidenceRef {
	var refs []domain.EvidenceRef
	goal := doc.Attrs["goal"]
	if doc.Kind == Goal {
		goal = doc.Attrs["id"]
	}
	walk(doc.Blocks, func(block *Block) {
		if (block.Tag == "evidence" || block.Tag == "ref") && block.Attrs["session"] != "" {
			if ref, err := evidenceRef(*block, goal); err == nil {
				refs = append(refs, ref)
			}
		}
	})
	return refs
}

func ValidAssetPath(name string) bool {
	if !strings.HasPrefix(name, "assets/") || !fs.ValidPath(name) || strings.ContainsAny(name, "\\%:?#") {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(part, ".") || strings.ContainsFunc(part, unicode.IsControl) {
			return false
		}
	}
	return true
}

func checkAsset(block Block, opts ValidateOptions, issue func(Block, string)) {
	src := block.Attrs["src"]
	if block.Tag == "diff" && src == "" {
		return
	}
	if !ValidAssetPath(src) {
		issue(block, "Use an asset path under assets/ without traversal.")
		return
	}
	if opts.AssetExists != nil && !opts.AssetExists(src) {
		issue(block, "Asset does not exist. Save it before referencing it.")
		return
	}
	if block.Tag != "dynamic" {
		return
	}
	if ext := strings.ToLower(path.Ext(src)); ext != ".html" && ext != ".htm" {
		issue(block, "Use a single HTML file for a dynamic asset.")
		return
	}
	if opts.ReadAsset != nil {
		data, err := opts.ReadAsset(src)
		if err != nil {
			issue(block, "Dynamic asset could not be read.")
		} else if err := ValidateDynamicAsset(data); err != nil {
			issue(block, err.Error())
		}
	}
}

func validLink(value string) bool {
	if value == "" || strings.ContainsAny(value, "\\") || strings.ContainsFunc(value, unicode.IsControl) {
		return false
	}
	link, err := url.Parse(value)
	if err != nil {
		return false
	}
	if strings.HasPrefix(value, "#") {
		return link.Fragment != ""
	}
	return (link.Scheme == "https" || link.Scheme == "http") && link.Hostname() != "" && link.User == nil
}

type ChartSpec struct {
	Version int                          `json:"version"`
	Type    string                       `json:"type"`
	X       string                       `json:"x"`
	Series  []ChartSeries                `json:"series"`
	Data    []map[string]json.RawMessage `json:"data"`
}

type ChartSeries struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// ValidateChart checks a ChartSpec JSON object, the same check a chart
// block and an Orb View chart node use.
func ValidateChart(value string) error { return validateChart(value) }

func validateChart(value string) error {
	var spec ChartSpec
	if err := json.Unmarshal([]byte(value), &spec); err != nil {
		return fmt.Errorf("Use valid ChartSpec JSON: %w", err)
	}
	if spec.Version != 1 || !slices.Contains(strings.Fields("bar line area scatter pie"), spec.Type) ||
		strings.TrimSpace(spec.X) == "" || len(spec.Series) == 0 || len(spec.Data) == 0 {
		return fmt.Errorf("Use ChartSpec version 1 with a supported type, x key, series, and data.")
	}
	seen := map[string]bool{spec.X: true}
	for _, series := range spec.Series {
		if strings.TrimSpace(series.Key) == "" || seen[series.Key] {
			return fmt.Errorf("Use distinct nonempty ChartSpec series keys.")
		}
		seen[series.Key] = true
	}
	for _, row := range spec.Data {
		cell := string(row[spec.X])
		if cell == "" || (cell[0] != '"' && !chartNumber(row[spec.X])) {
			return fmt.Errorf("Provide an x-axis string or number in every ChartSpec row.")
		}
		for _, series := range spec.Series {
			if !chartNumber(row[series.Key]) {
				return fmt.Errorf("Provide a number for series %q in every ChartSpec row.", series.Key)
			}
		}
	}
	return nil
}

func chartNumber(raw json.RawMessage) bool {
	var number *float64
	return json.Unmarshal(raw, &number) == nil && number != nil
}
