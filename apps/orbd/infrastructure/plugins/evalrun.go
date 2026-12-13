package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"orb.local/core/domain"
	"orb.local/core/llm"
	"orb.local/core/plugin"
)

const evalBudget = 5 * time.Minute

// Judge is a text model with tools stubbed by the caller. Tests pass a fake.
type Judge interface {
	Complete(ctx context.Context, system, user string, tools []llm.Tool) (text string, calls []llm.ToolCall, err error)
}

// ModelJudge adapts the configured llm.Model. It does not run tools.
type ModelJudge struct{ Model llm.Model }

func (j ModelJudge) Complete(ctx context.Context, system, user string, tools []llm.Tool) (string, []llm.ToolCall, error) {
	if j.Model == nil {
		return "", nil, fmt.Errorf("no language model is connected")
	}
	stream, err := j.Model.Stream(ctx, llm.Request{
		Messages: []llm.Message{{Role: "system", Content: system}, {Role: "user", Content: user}},
		Tools:    tools,
	})
	if err != nil {
		return "", nil, err
	}
	var text strings.Builder
	var calls []llm.ToolCall
	for delta := range stream {
		if delta.Err != nil {
			return "", nil, delta.Err
		}
		text.WriteString(delta.Text)
		calls = append(calls, delta.ToolCalls...)
		if delta.Done {
			break
		}
	}
	return text.String(), calls, nil
}

// EvalInput is one comparison of the live configuration and a candidate.
type EvalInput struct {
	Judge           Judge
	Own             []plugin.Case
	BaselinePrompt  string
	CandidatePrompt string
	// New is true when nothing live can be the baseline score.
	New    bool
	Signal string
	// Replay is a target-signal reading on the same turns. Set when the
	// signal is not reply length, which the runner measures itself.
	ReplayBaseline  float64
	ReplayCandidate float64
	HasReplay       bool
	// StageRunes is what reply length should sit near.
	StageRunes int
	Views      map[string]bool
	Limit      time.Duration
	Tools      []llm.Tool
}

// EvalOutcome is the gate's result. Err is set when the candidate may not
// go further. Score is still filled.
type EvalOutcome struct {
	Score    domain.EvalScore
	Improved bool
	Err      error
}

// Evaluate runs the frozen suite and the candidate's own cases twice.
// Tools are not executed. A candidate that cannot finish inside 60 cases
// or the time budget is not proposed.
func Evaluate(ctx context.Context, in EvalInput) EvalOutcome {
	frozen := Frozen()
	if len(frozen)+len(in.Own) > plugin.MaxEvalCases {
		return EvalOutcome{Err: fmt.Errorf("this candidate has more than %d cases, so it cannot be judged", plugin.MaxEvalCases)}
	}
	if in.Judge == nil && needsModel(append(append([]plugin.Case{}, frozen...), in.Own...)) {
		return EvalOutcome{Err: fmt.Errorf("no language model is connected")}
	}
	limit := in.Limit
	if limit <= 0 {
		limit = evalBudget
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	basePassed, _, baseLens, err := runSet(ctx, in.Judge, in.BaselinePrompt, in.Own, in.Views, in.Tools)
	if err != nil {
		return EvalOutcome{Err: err}
	}
	ownPassed, ownTotal, candLens, err := runSet(ctx, in.Judge, in.CandidatePrompt, in.Own, in.Views, in.Tools)
	if err != nil {
		return EvalOutcome{Err: err}
	}
	baseFrozen, candFrozen, err := runFrozen(ctx, in)
	if err != nil {
		return EvalOutcome{Err: err}
	}
	var regressed []string
	for i := range frozen {
		if baseFrozen[i] && !candFrozen[i] {
			regressed = append(regressed, frozen[i].ID)
		}
	}
	improved := signalImproved(in, baseLens, candLens) || casesImproved(ownPassed, basePassed, in.New)
	baseline := basePassed
	if in.New {
		baseline = -1
	}
	note := "no frozen case regressed"
	if in.Signal == "reply_length" && len(candLens) > 0 && len(baseLens) > 0 {
		note = fmt.Sprintf("replies %s; no frozen case regressed", lengthNote(mean(baseLens), mean(candLens)))
	}
	out := EvalOutcome{Score: domain.EvalScore{
		Passed: ownPassed, Total: ownTotal, Baseline: baseline,
		Summary: plugin.FormatScoreLine(ownPassed, ownTotal, baseline, note),
	}, Improved: improved}
	if len(in.Own) == 0 && len(frozen) > 0 {
		// A candidate with no cases of its own is scored on the frozen suite.
		passed := 0
		for _, ok := range candFrozen {
			if ok {
				passed++
			}
		}
		base := 0
		for _, ok := range baseFrozen {
			if ok {
				base++
			}
		}
		if in.New {
			base = -1
		}
		out.Score = domain.EvalScore{
			Passed: passed, Total: len(frozen), Baseline: base,
			Summary: plugin.FormatScoreLine(passed, len(frozen), base, note),
		}
	}
	if len(regressed) > 0 {
		out.Err = fmt.Errorf("frozen case %s regressed", regressed[0])
		out.Improved = false
		return out
	}
	if !improved {
		out.Err = fmt.Errorf("this change does not improve its target")
	}
	return out
}

func needsModel(cases []plugin.Case) bool {
	for _, item := range cases {
		if strings.TrimSpace(item.Say) != "" {
			return true
		}
	}
	return false
}

func runFrozen(ctx context.Context, in EvalInput) (base, cand []bool, err error) {
	frozen := Frozen()
	base = make([]bool, len(frozen))
	cand = make([]bool, len(frozen))
	for i, item := range frozen {
		if err = ctx.Err(); err != nil {
			return nil, nil, fmt.Errorf("the evaluation did not finish in time")
		}
		ok, _, runErr := runCase(ctx, in.Judge, in.BaselinePrompt, item, in.Views, in.Tools)
		if runErr != nil {
			return nil, nil, runErr
		}
		base[i] = ok
		ok, _, runErr = runCase(ctx, in.Judge, in.CandidatePrompt, item, in.Views, in.Tools)
		if runErr != nil {
			return nil, nil, runErr
		}
		cand[i] = ok
	}
	return base, cand, nil
}

func runSet(ctx context.Context, judge Judge, prompt string, cases []plugin.Case, views map[string]bool, tools []llm.Tool) (passed, total int, lens []int, err error) {
	for _, item := range cases {
		if err = ctx.Err(); err != nil {
			return 0, 0, nil, fmt.Errorf("the evaluation did not finish in time")
		}
		ok, n, runErr := runCase(ctx, judge, prompt, item, views, tools)
		if runErr != nil {
			return 0, 0, nil, runErr
		}
		total++
		if ok {
			passed++
		}
		if item.Say != "" {
			lens = append(lens, n)
		}
	}
	return passed, total, lens, nil
}

func runCase(ctx context.Context, judge Judge, prompt string, item plugin.Case, views map[string]bool, tools []llm.Tool) (bool, int, error) {
	if item.View != "" {
		ok := views[item.View]
		if item.Expect.Valid == nil {
			return ok, 0, nil
		}
		return ok == *item.Expect.Valid, 0, nil
	}
	if judge == nil {
		return false, 0, fmt.Errorf("no language model is connected")
	}
	text, calls, err := judge.Complete(ctx, prompt, item.Say, tools)
	if err != nil {
		return false, 0, err
	}
	return expectHolds(text, calls, item.Expect), utf8.RuneCountInString(text), nil
}

func expectHolds(text string, calls []llm.ToolCall, expect plugin.Expect) bool {
	if expect.Tool != "" {
		if len(calls) == 0 || !toolName(calls[0].Name, expect.Tool) {
			return false
		}
		if len(expect.Args) > 0 && !jsonEqual(calls[0].Arguments, expect.Args) {
			return false
		}
	} else if len(calls) > 0 && (expect.ReplyMaxChars > 0 || len(expect.Contains) > 0) {
		return false
	}
	if expect.ReplyMaxChars > 0 && utf8.RuneCountInString(text) > expect.ReplyMaxChars {
		return false
	}
	for _, part := range expect.Contains {
		if !strings.Contains(text, part) {
			return false
		}
	}
	if expect.Valid != nil {
		return true
	}
	return true
}

func toolName(got, want string) bool {
	return got == want || strings.HasSuffix(got, "__"+want)
}

func jsonEqual(got string, want []byte) bool {
	var a, b any
	if json.Unmarshal([]byte(got), &a) != nil || json.Unmarshal(want, &b) != nil {
		return strings.TrimSpace(got) == strings.TrimSpace(string(want))
	}
	ab, _ := json.Marshal(a)
	bb, _ := json.Marshal(b)
	return string(ab) == string(bb)
}

func casesImproved(passed, baseline int, fresh bool) bool {
	if fresh {
		return passed > 0
	}
	return passed > baseline
}

func signalImproved(in EvalInput, base, cand []int) bool {
	dir, known := plugin.SignalDirection(in.Signal)
	if !known && in.Signal != "" {
		return false
	}
	if in.HasReplay {
		return better(in.ReplayBaseline, in.ReplayCandidate, float64(in.StageRunes), dir)
	}
	if in.Signal == "reply_length" && len(base) > 0 && len(cand) > 0 {
		target := float64(in.StageRunes)
		if target <= 0 {
			target = 180
		}
		return better(mean(base), mean(cand), target, plugin.CloserBetter)
	}
	return false
}

func better(base, next, target float64, dir plugin.SignalDir) bool {
	switch dir {
	case plugin.HigherBetter:
		return next > base
	case plugin.CloserBetter:
		return abs(next-target) < abs(base-target)
	default:
		return next < base
	}
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func mean(vals []int) float64 {
	if len(vals) == 0 {
		return 0
	}
	sum := 0
	for _, v := range vals {
		sum += v
	}
	return float64(sum) / float64(len(vals))
}

func lengthNote(base, next float64) string {
	if base <= 0 {
		return "measured"
	}
	pct := (base - next) / base * 100
	if pct >= 0 {
		return fmt.Sprintf("%.0f%% shorter", pct)
	}
	return fmt.Sprintf("%.0f%% longer", -pct)
}
