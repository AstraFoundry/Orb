package plugin

import (
	"strings"
	"testing"
)

func TestParseEvals(t *testing.T) {
	data := []byte("" +
		`{"id":"starts-timer","say":"start","expect":{"tool":"start_focus","args":{"minutes":25}}}` + "\n" +
		`{"id":"card-valid","view":"today","expect":{"valid":true}}` + "\n")
	cases, problems := ParseEvals("evals/basic.jsonl", data)
	if len(problems) != 0 || len(cases) != 2 || cases[0].Expect.Tool != "start_focus" {
		t.Fatal(problemText(problems))
	}
}

func TestParseEvalProblems(t *testing.T) {
	tests := []struct {
		name string
		line string
		want string
	}{
		{"both", `{"id":"a","say":"hi","view":"today","expect":{"valid":true}}`, "not both"},
		{"neither", `{"id":"a","expect":{"valid":true}}`, "say or view"},
		{"dup", `{"id":"a","say":"one","expect":{"contains":["ok"]}}` + "\n" + `{"id":"a","say":"two","expect":{"contains":["ok"]}}`, "already used"},
		{"unknown", `{"id":"a","say":"hi","expect":{"valid":true},"extra":1}`, "does not use"},
		{"empty expect", `{"id":"a","say":"hi","expect":{}}`, "expects"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, problems := ParseEvals("evals/basic.jsonl", []byte(test.line))
			if !hasProblem(problems, test.want) {
				t.Fatalf("want %q in %s", test.want, problemText(problems))
			}
			if problems[0].Line == 0 && test.name != "dup" {
				t.Fatalf("line: %+v", problems)
			}
		})
	}
	var b strings.Builder
	for i := 0; i < MaxEvalCases+1; i++ {
		b.WriteString(`{"id":"c`)
		b.WriteString(itoa(i))
		b.WriteString(`","say":"hi","expect":{"valid":true}}`)
		b.WriteByte('\n')
	}
	_, problems := ParseEvals("evals/many.jsonl", []byte(b.String()))
	if !hasProblem(problems, "60") {
		t.Fatal(problemText(problems))
	}
}
