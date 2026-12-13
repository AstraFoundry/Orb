package plugin

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"orb.local/core/domain"
	"orb.local/core/surface"
)

// ViewFile is a card or page view (ui-contract §2.3).
type ViewFile struct {
	Title  string
	Icon   string
	Source ViewSource
	Tree   *domain.ViewNode
}

// ViewSource says where the tree comes from.
type ViewSource struct {
	Kind   string
	Tool   string
	Every  string
	On     []string
	Prompt string
}

// ParseView checks a view file. Chart nodes are checked with surface.ValidateChart.
func ParseView(file string, data []byte) (ViewFile, []domain.PluginProblem) {
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return ViewFile{}, []domain.PluginProblem{problem(file, 1, "The view file is empty.", "Give it a title, a source, and a tree when the source is static.")}
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil || top == nil {
		if err == nil {
			return ViewFile{}, []domain.PluginProblem{problem(file, 1, "A view file must be a JSON object.", "Start it with a title and a source.")}
		}
		item := jsonProblem(file, data, err)
		item.Message = "This view file is not valid JSON."
		return ViewFile{}, []domain.PluginProblem{item}
	}
	problems := walkUnknown(file, data, top, viewShape)
	var dto struct {
		Title  string          `json:"title"`
		Icon   string          `json:"icon"`
		Source json.RawMessage `json:"source"`
		Tree   json.RawMessage `json:"tree"`
	}
	if err := json.Unmarshal(data, &dto); err != nil {
		problems = append(problems, jsonProblem(file, data, err))
		return ViewFile{}, problems
	}
	view := ViewFile{Title: dto.Title, Icon: dto.Icon}
	if strings.TrimSpace(dto.Title) == "" {
		problems = append(problems, problem(file, lineOf(data, "title"), "Give the view a title.", "The card header uses it."))
	} else if utf8.RuneCountInString(dto.Title) > 80 {
		problems = append(problems, problem(file, lineOf(data, "title"), "Keep the view title to 80 characters.", "Shorten it."))
	}
	if dto.Icon != "" && !contribPattern.MatchString(dto.Icon) {
		problems = append(problems, problem(file, lineOf(data, "icon"), "Name an icon from Orb's set in lowercase with dashes.", "Or leave the icon empty."))
	}
	if len(bytes.TrimSpace(dto.Source)) == 0 {
		problems = append(problems, problem(file, 0, "Set source.kind to static, tool, or model.", "static reads tree. tool calls the plugin's connector. model writes the tree from a prompt."))
		return view, problems
	}
	var sourceTop map[string]json.RawMessage
	if json.Unmarshal(dto.Source, &sourceTop) != nil || !isJSONObject(dto.Source) {
		problems = append(problems, problem(file, lineOf(data, "source"), "Source must be an object.", "Set kind to static, tool, or model."))
		return view, problems
	}
	problems = append(problems, walkUnknown(file, data, sourceTop, sourceShape)...)
	var source struct {
		Kind   string   `json:"kind"`
		Tool   string   `json:"tool"`
		Every  string   `json:"every"`
		On     []string `json:"on"`
		Prompt string   `json:"prompt"`
	}
	if err := json.Unmarshal(dto.Source, &source); err != nil {
		problems = append(problems, jsonProblem(file, data, err))
		return view, problems
	}
	view.Source = ViewSource{Kind: source.Kind, Tool: source.Tool, Every: source.Every, On: source.On, Prompt: source.Prompt}
	for _, event := range source.On {
		if !contains(HookEvents, event) {
			problems = append(problems, problem(file, lineOf(data, "on"), fmt.Sprintf("Unknown view event %q.", event), "Use an event from spec §4.5."))
		}
	}
	switch source.Kind {
	case "static":
		if source.Tool != "" || source.Prompt != "" || source.Every != "" {
			problems = append(problems, problem(file, lineOf(data, "kind"), "A static view is the tree in the file.", "Remove tool, prompt, and every."))
		}
		if len(bytes.TrimSpace(dto.Tree)) == 0 || string(bytes.TrimSpace(dto.Tree)) == "null" {
			problems = append(problems, problem(file, lineOf(data, "tree"), "A static view needs a tree.", "Put an Orb View tree in the file."))
			return view, problems
		}
	case "tool":
		if !toolNamePattern.MatchString(source.Tool) {
			problems = append(problems, problem(file, lineOf(data, "tool"), "Name the connector tool that returns the tree.", "Use the plugin's own tool."))
		}
		if source.Prompt != "" {
			problems = append(problems, problem(file, lineOf(data, "prompt"), "A tool view does not take a prompt.", "The tool returns the tree."))
		}
		if msg := everyAtLeast(source.Every, 10*time.Second); msg != "" {
			problems = append(problems, problem(file, lineOf(data, "every"), "Read a tool view at least every 10s.", "Set every to 10s or slower."))
		}
	case "model":
		if strings.TrimSpace(source.Prompt) == "" {
			problems = append(problems, problem(file, lineOf(data, "prompt"), "Give the model view a prompt.", "The model writes the tree from it."))
		}
		if source.Tool != "" {
			problems = append(problems, problem(file, lineOf(data, "tool"), "A model view does not call a tool.", "Remove tool."))
		}
		if msg := everyAtLeast(source.Every, 10*time.Minute); msg != "" {
			problems = append(problems, problem(file, lineOf(data, "every"), "Read a model view at least every 10m.", "Set every to 10m or slower."))
		}
	default:
		problems = append(problems, problem(file, lineOf(data, "kind"), fmt.Sprintf("Unknown view source %q.", source.Kind), "Use static, tool, or model."))
		return view, problems
	}
	if len(bytes.TrimSpace(dto.Tree)) > 0 && string(bytes.TrimSpace(dto.Tree)) != "null" {
		var tree domain.ViewNode
		if err := json.Unmarshal(dto.Tree, &tree); err != nil {
			problems = append(problems, problem(file, lineOf(data, "tree"), "The tree is not an Orb View.", "Use a component from Orb View v1."))
		} else {
			view.Tree = &tree
			for _, item := range domain.ValidateView(tree) {
				hint := "At the root of the view."
				if item.Path != "" {
					hint = "At " + item.Path + "."
				}
				problems = append(problems, problem(file, 0, item.Message, hint))
			}
			problems = append(problems, chartProblems(file, tree)...)
		}
	}
	return view, problems
}

func chartProblems(file string, node domain.ViewNode) []domain.PluginProblem {
	var problems []domain.PluginProblem
	if node.Type == "chart" {
		if err := surface.ValidateChart(string(node.Chart)); err != nil {
			problems = append(problems, problem(file, 0, "The chart is not a ChartSpec.", err.Error()))
		}
	}
	for _, child := range node.Children {
		problems = append(problems, chartProblems(file, child)...)
	}
	return problems
}

// Localize translates a static tree. table maps English strings to the
// user's language. Text that is not a key is left as it is.
func Localize(tree domain.ViewNode, table map[string]string) domain.ViewNode {
	if len(table) == 0 {
		return tree
	}
	return translate(tree, table)
}

func translate(node domain.ViewNode, table map[string]string) domain.ViewNode {
	node.Text = tr(table, node.Text)
	node.Title = tr(table, node.Title)
	node.Detail = tr(table, node.Detail)
	node.Label = tr(table, node.Label)
	node.Value = tr(table, node.Value)
	node.Trailing = tr(table, node.Trailing)
	node.Placeholder = tr(table, node.Placeholder)
	if node.Action != nil {
		action := *node.Action
		action.Text = tr(table, action.Text)
		action.Confirm = tr(table, action.Confirm)
		node.Action = &action
	}
	if node.Options != nil {
		options := make([]domain.ViewOption, len(node.Options))
		for i, option := range node.Options {
			option.Label = tr(table, option.Label)
			options[i] = option
		}
		node.Options = options
	}
	if node.Children != nil {
		children := make([]domain.ViewNode, len(node.Children))
		for i, child := range node.Children {
			children[i] = translate(child, table)
		}
		node.Children = children
	}
	return node
}

func tr(table map[string]string, text string) string {
	if text == "" {
		return text
	}
	if value, ok := table[text]; ok && strings.TrimSpace(value) != "" {
		return value
	}
	return text
}

func parseEvery(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty")
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("bad duration")
	}
	return d, nil
}

func everyAtLeast(s string, min time.Duration) string {
	d, err := parseEvery(s)
	if err != nil || d < min {
		return "short"
	}
	return ""
}

func validTimestamp(s string) bool {
	_, err := time.Parse(time.RFC3339, strings.TrimSpace(s))
	return err == nil
}

var (
	viewShape   = shape("title", "icon", "source", "tree")
	sourceShape = shape("kind", "tool", "every", "on", "prompt")
)
