package brain

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"orb.local/core/llm"
)

// record is one saved profile plus the chat models Republic listed for it.
// Models is omitted until a list has been read. The key itself is never stored.
type record struct {
	llm.Profile
	Models []string `json:"Models,omitempty"`
}

// ReadProfiles loads models.json. A missing file is an empty list.
func ReadProfiles(dir string) ([]llm.Profile, error) {
	profiles, _, err := readCatalog(dir)
	return profiles, err
}

// WriteProfiles replaces models.json and keeps model lists already stored
// for the same profile ids. The file holds key references, never keys.
func WriteProfiles(dir string, profiles []llm.Profile) error {
	_, lists, err := readCatalog(dir)
	if err != nil {
		return err
	}
	return writeCatalog(dir, profiles, lists)
}

func readCatalog(dir string) ([]llm.Profile, map[string][]string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "models.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if len(bytesTrim(raw)) == 0 {
		return nil, nil, nil
	}
	var records []record
	if err := json.Unmarshal(raw, &records); err != nil {
		return nil, nil, err
	}
	profiles := make([]llm.Profile, len(records))
	lists := map[string][]string{}
	for i, rec := range records {
		profiles[i] = rec.Profile
		if len(rec.Models) > 0 {
			lists[rec.ID] = append([]string(nil), rec.Models...)
		}
	}
	return profiles, lists, nil
}

func writeCatalog(dir string, profiles []llm.Profile, lists map[string][]string) error {
	if dir == "" {
		return errSave
	}
	records := make([]record, len(profiles))
	for i, profile := range profiles {
		records[i] = record{Profile: profile, Models: append([]string(nil), lists[profile.ID]...)}
	}
	raw, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	path := filepath.Join(dir, "models.json")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Merge updates the profile for the same provider, or appends it.
func Merge(have []llm.Profile, next llm.Profile) []llm.Profile {
	provider := ProviderOf(next)
	out := append([]llm.Profile(nil), have...)
	for i, p := range out {
		if p.ID == next.ID || ProviderOf(p) == provider {
			if p.ID != "" {
				next.ID = p.ID
			}
			out[i] = next
			return out
		}
	}
	return append(out, next)
}

func bytesTrim(raw []byte) []byte {
	i, j := 0, len(raw)
	for i < j && (raw[i] == ' ' || raw[i] == '\n' || raw[i] == '\t' || raw[i] == '\r') {
		i++
	}
	for j > i && (raw[j-1] == ' ' || raw[j-1] == '\n' || raw[j-1] == '\t' || raw[j-1] == '\r') {
		j--
	}
	return raw[i:j]
}
