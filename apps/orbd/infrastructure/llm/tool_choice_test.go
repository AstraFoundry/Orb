package llm

import (
	"testing"

	core "orb.local/core/llm"
)

func TestRequiredProposalOptions(t *testing.T) {
	profile := core.Profile{Kind: core.OpenAICompatible, BaseURL: "https://api.deepseek.com"}
	req := core.Request{RequireTool: true, Tools: []core.Tool{{Name: "select_context"}}}
	opts := requestOptions(profile, "chat", "deepseek", req)
	if opts["tool_choice"] != "required" || opts["parallel_tool_calls"] != nil {
		t.Fatal(opts)
	}
	for _, tc := range []string{"conversation", "different host", "no tools", "multiple tools", "reasoning"} {
		p, r := profile, req
		switch tc {
		case "conversation":
			r.RequireTool = false
		case "different host":
			p.BaseURL = "https://example.org"
		case "no tools":
			r.Tools = nil
		case "multiple tools":
			r.Tools = append(r.Tools, core.Tool{Name: "other"})
		case "reasoning":
			p.Reasoning = true
		}
		opts := requestOptions(p, "chat", "deepseek", r)
		if opts["tool_choice"] != nil || opts["temperature"] != nil {
			t.Fatal(tc, opts)
		}
	}
}

func TestCompatibleChoiceDoesNotDependOnReasoningOption(t *testing.T) {
	for _, send := range []bool{true, false} {
		p := core.Profile{Kind: core.OpenAICompatible, SupportsToolChoice: true, SendReasoningEffort: send}
		req := core.Request{RequireTool: true, Tools: []core.Tool{{Name: "evaluate"}}}
		for _, tc := range []string{"required", "unsupported", "optional", "multiple", "absent", "reasoning"} {
			prof, request := p, req
			switch tc {
			case "unsupported":
				prof.SupportsToolChoice = false
			case "optional":
				request.RequireTool = false
			case "multiple":
				request.Tools = append(request.Tools, core.Tool{Name: "other"})
			case "absent":
				request.Tools = nil
			case "reasoning":
				prof.Reasoning = true
			}
			opts := requestOptions(prof, "chat", "", request)
			if (opts["tool_choice"] == "required") != (tc == "required") || (opts["temperature"] != nil) != (tc == "required") || opts["parallel_tool_calls"] != nil {
				t.Errorf("%s: %v", tc, opts)
			}
		}
	}
}
