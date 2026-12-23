//go:build darwin && cgo

package integration

import (
	"errors"
	"net"
	"net/url"
	"os"
	"strings"
	"testing"

	"orb.local/core/llm"
	"orb.local/orbd/infrastructure/brain"
)

// Reuse Orb's anonymous local provider for loopback proxies. Never send
// a key from the baseline provider or change the resident profile.
func trialProfile(model, base, baseline string) (llm.Profile, error) {
	effort := os.Getenv("ORB_TRIAL_REASONING_EFFORT")
	if effort != "" && effort != "none" {
		return llm.Profile{}, errors.New("unsupported trial reasoning effort")
	}
	if model == "" && base == "" {
		return brain.ProfileFor("deepseek", baseline, "")
	}
	u, err := url.Parse(base)
	if err != nil || strings.TrimSpace(model) == "" || !net.ParseIP(u.Hostname()).IsLoopback() || u.ForceQuery {
		return llm.Profile{}, errors.New("local trials require a model and a loopback API base")
	}
	p, err := brain.ProfileFor("local", model, base)
	p.SendReasoningEffort = effort == "none"
	switch os.Getenv("ORB_TRIAL_TOOL_CHOICE") {
	case "":
	case "required":
		p.SupportsToolChoice = true
	default:
		return llm.Profile{}, errors.New("unsupported trial tool choice")
	}
	return p, err
}

func trialActor() (llm.Profile, error) {
	return trialProfile(os.Getenv("ORB_TRIAL_MODEL"), os.Getenv("ORB_TRIAL_BASE_URL"), "deepseek-flash")
}

func TestTrialProfile(t *testing.T) {
	t.Setenv("ORB_TRIAL_REASONING_EFFORT", "none")
	t.Setenv("ORB_TRIAL_TOOL_CHOICE", "required")
	base := "http://127.0.0.1:15721/opencode/example/v1"
	p, err := trialProfile("example", base, "baseline")
	if err != nil || p.BaseURL != base || p.Model != "example" || p.KeyRef != "" || p.ID != "local" || !p.SendReasoningEffort || !p.SupportsToolChoice {
		t.Fatal("invalid local profile", err)
	}
	p, err = trialProfile("", "", "baseline")
	if err != nil || p.Model != "baseline" || p.KeyRef == "" {
		t.Fatal("lost baseline", err)
	}
	for _, bad := range []string{"", "http://example.net/v1", "http://127.0.0.1.example.net", "http://user@127.0.0.1/v1", base + "?token=test", base + "#fragment", "file://127.0.0.1/path"} {
		if _, err := trialProfile("example", bad, "baseline"); err == nil {
			t.Fatal("unsafe or incomplete profile", bad)
		}
	}
	if _, err := trialProfile("", base, "baseline"); err == nil {
		t.Fatal("missing model")
	}
}
