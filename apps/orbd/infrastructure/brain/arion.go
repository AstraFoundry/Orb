package brain

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"orb.local/core/domain"
)

// Arion's cloud-polish items. The provider password is a JSON credential.
// The pointer account names the active provider and holds no API key.
// ChatGPT is omitted: its item is a refresh token, which Orb does not read.
const (
	arionService = "Arion"
	arionPointer = "cloud-polish"
)

// arionProviders are the BYOK providers Arion can have configured.
var arionProviders = []string{
	"deepseek", "openai", "anthropic", "google", "openrouter",
	"openai-compatible", "anthropic-compatible",
}

// providerField matches a provider id inside a keychain attribute dump.
// The pointer's password is {"provider":"<id>"} and is not a secret, but
// find-generic-password prints it only with -g or -w, which can prompt.
// Startup therefore reads the attribute dump and uses a provider field
// when one is present there.
var providerField = regexp.MustCompile(`"provider"\s*:\s*"([a-z0-9][a-z0-9-]*)"`)

type arionCredential struct {
	Provider     string `json:"provider"`
	APIKey       string `json:"apiKey"`
	RefreshToken string `json:"refreshToken"`
	Model        string `json:"model"`
	BaseURL      string `json:"baseUrl"`
}

func (s *Service) listArion(ctx context.Context) ([]domain.BrainSource, error) {
	dump, err := s.Keys.Attributes(ctx, s.arionServiceName(), arionPointer)
	active := ""
	if err == nil {
		active = providerFromDump(dump)
	}
	model := ""
	if active != "" {
		model = s.readCloudModel()
	}
	var out []domain.BrainSource
	for _, id := range arionProviders {
		if id == "chatgpt" {
			continue
		}
		ok, err := s.Keys.Exists(ctx, s.arionServiceName(), arionPointer+"/"+id)
		if err != nil || !ok {
			continue
		}
		src := domain.BrainSource{ID: "arion:" + id, Provider: id, From: "arion"}
		if id == active {
			src.Model = model
		}
		out = append(out, src)
	}
	if active == "" && len(out) == 1 {
		out[0].Model = s.readCloudModel()
	}
	return out, nil
}

func providerFromDump(dump string) string {
	m := providerField.FindStringSubmatch(dump)
	if len(m) != 2 || m[1] == "chatgpt" || !Known(m[1]) {
		return ""
	}
	return m[1]
}

func (s *Service) arionServiceName() string {
	if s.ArionService != "" {
		return s.ArionService
	}
	return arionService
}

func (s *Service) readCloudModel() string {
	path := s.arionPreferences()
	if path == "" {
		return ""
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var prefs struct {
		CloudModel string `json:"cloudModel"`
	}
	if json.Unmarshal(raw, &prefs) != nil {
		return ""
	}
	return strings.TrimSpace(prefs.CloudModel)
}

func (s *Service) arionPreferences() string {
	if s.ArionSupport != "" {
		return filepath.Join(s.ArionSupport, "preferences.json")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, "Library", "Application Support", "Arion", "preferences.json")
}

func parseArionCredential(raw string) (arionCredential, error) {
	var c arionCredential
	if json.Unmarshal([]byte(raw), &c) != nil {
		return arionCredential{}, errNotSetup
	}
	if c.Provider == "chatgpt" || (c.RefreshToken != "" && strings.TrimSpace(c.APIKey) == "") {
		return arionCredential{}, errChatGPT
	}
	if strings.TrimSpace(c.APIKey) == "" {
		return arionCredential{}, errNoKey
	}
	return c, nil
}
