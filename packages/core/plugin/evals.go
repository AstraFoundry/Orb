package plugin

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"orb.local/core/domain"
)

// MaxEvalCases is the most cases one plugin may ship (self-improvement §5).
const MaxEvalCases = 60

// Case is one JSONL eval case.
type Case struct {
	ID     string
	Say    string
	View   string
	Expect Expect
}

// Expect is what a case demands.
type Expect struct {
	Tool          string
	Args          json.RawMessage
	ReplyMaxChars int
	Contains      []string
	Valid         *bool
}

// ParseEvals reads evals/*.jsonl. Problems carry the file line.
// More than MaxEvalCases is a problem; the cases are still returned.
func ParseEvals(file string, data []byte) ([]Case, []domain.PluginProblem) {
	var cases []Case
	var problems []domain.PluginProblem
	seen := map[string]int{}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 0, 64*1024), maxFileBytes)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		item, probs := parseEvalLine(file, lineNo, line)
		problems = append(problems, probs...)
		if item.ID == "" && len(probs) > 0 {
			continue
		}
		if item.ID != "" {
			if prev, ok := seen[item.ID]; ok {
				problems = append(problems, problem(file, lineNo, fmt.Sprintf("Eval id %s is already used on line %d.", item.ID, prev), "Give each case its own id."))
			} else {
				seen[item.ID] = lineNo
			}
		}
		cases = append(cases, item)
	}
	if err := scanner.Err(); err != nil {
		problems = append(problems, problem(file, 0, "The eval file could not be read.", "Keep each case on one line, under 1 MB."))
	}
	if len(cases) > MaxEvalCases {
		problems = append(problems, problem(file, 0, fmt.Sprintf("Keep evals to %d cases. This file has %d.", MaxEvalCases, len(cases)), "Split the rest into another draft, or drop cases."))
	}
	return cases, problems
}

func parseEvalLine(file string, lineNo int, line string) (Case, []domain.PluginProblem) {
	dec := json.NewDecoder(strings.NewReader(line))
	dec.DisallowUnknownFields()
	var dto struct {
		ID     string `json:"id"`
		Say    string `json:"say"`
		View   string `json:"view"`
		Expect struct {
			Tool          string          `json:"tool"`
			Args          json.RawMessage `json:"args"`
			ReplyMaxChars int             `json:"reply_max_chars"`
			Contains      []string        `json:"contains"`
			Valid         *bool           `json:"valid"`
		} `json:"expect"`
	}
	if err := dec.Decode(&dto); err != nil {
		item := jsonProblem(file, []byte(line), err)
		item.Line = lineNo
		if unknownField(err) {
			item.Message = "This eval case has a field the spec does not use."
			item.Hint = "Use id, say or view, and expect."
		} else {
			item.Message = "This eval line is not a JSON object."
			item.Hint = "One case per line: id, say or view, and expect."
		}
		return Case{}, []domain.PluginProblem{item}
	}
	var problems []domain.PluginProblem
	if strings.TrimSpace(dto.ID) == "" {
		problems = append(problems, problem(file, lineNo, "Give the eval case an id.", "A short word the report can name."))
	}
	say := strings.TrimSpace(dto.Say)
	view := strings.TrimSpace(dto.View)
	switch {
	case say != "" && view != "":
		problems = append(problems, problem(file, lineNo, "An eval case says something or checks a view, not both.", "Use say for a turn, or view for a card."))
	case say == "" && view == "":
		problems = append(problems, problem(file, lineNo, "An eval case needs say or view.", "say is the user's words. view is a card id."))
	}
	expect := dto.Expect
	if expect.Tool == "" && len(bytes.TrimSpace(expect.Args)) == 0 && expect.ReplyMaxChars == 0 && len(expect.Contains) == 0 && expect.Valid == nil {
		problems = append(problems, problem(file, lineNo, "Say what the case expects.", "Use tool, args, reply_max_chars, contains, or valid."))
	}
	if len(bytes.TrimSpace(expect.Args)) > 0 && !isJSONObject(expect.Args) {
		problems = append(problems, problem(file, lineNo, "Eval args must be a JSON object.", "Match the tool's parameters."))
	}
	if expect.ReplyMaxChars < 0 {
		problems = append(problems, problem(file, lineNo, "reply_max_chars cannot be negative.", "Use a character cap, or leave it out."))
	}
	for _, part := range expect.Contains {
		if strings.TrimSpace(part) == "" {
			problems = append(problems, problem(file, lineNo, "contains entries must be text.", "Drop the empty string."))
		}
	}
	return Case{
		ID: dto.ID, Say: dto.Say, View: dto.View,
		Expect: Expect{Tool: expect.Tool, Args: expect.Args, ReplyMaxChars: expect.ReplyMaxChars, Contains: expect.Contains, Valid: expect.Valid},
	}, problems
}
