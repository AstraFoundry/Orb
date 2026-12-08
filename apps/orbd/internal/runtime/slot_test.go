package runtime

import (
	"testing"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/orbd/infrastructure/keychain"
)

func TestSlotHealthNamesTheModelInUse(t *testing.T) {
	slot := &modelSlot{}
	empty := slot.Health()
	if empty.State != application.NotReady || empty.Detail != "" || empty.Progress != -1 {
		t.Fatalf("empty %+v", empty)
	}
	if got := brainDependency(nil); got.State != application.NotReady || got.Detail != "" {
		t.Fatalf("nil %+v", got)
	}
	err := slot.install([]llm.Profile{{
		ID: "deepseek", Kind: llm.OpenAICompatible, BaseURL: "https://api.deepseek.com",
		Model: "deepseek-flash", KeyRef: "brain/deepseek",
	}}, "deepseek", &keychain.Store{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := slot.Health()
	if got.State != application.Ready || got.Detail != "DeepSeek · deepseek-flash" || got.Progress != -1 {
		t.Fatalf("%+v", got)
	}
	if brainDependency(slot).Detail != got.Detail {
		t.Fatalf("overlay %q", brainDependency(slot).Detail)
	}
}
