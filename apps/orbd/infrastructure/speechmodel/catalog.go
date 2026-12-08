package speechmodel

import (
	_ "embed"
	"encoding/json"
)

// catalogJSON is Orb's copy of Arion's qwen3-asr-1.7b-gguf-q8 catalog entry
// (URL, sha256, size, member, speech.cpp 0.8.11, 16 kHz mono) plus the
// Hugging Face mirror Arion uses when huggingface.co cannot be reached.
//
//go:embed catalog.json
var catalogJSON []byte

// Artifact is one pinned recognition file.
type Artifact struct {
	ID       string
	Name     string
	File     string
	URL      string
	SHA256   string
	Size     int64
	Mirrors  map[string][]string
	Runtime  string
	Version  string
	Rate     int
	Channels int
}

type catalogFile struct {
	URL       string `json:"url"`
	Member    string `json:"member"`
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"sizeBytes"`
}

type catalogDoc struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Runtime struct {
		Engine  string `json:"engine"`
		Version string `json:"version"`
	} `json:"runtime"`
	Audio struct {
		SampleRate int `json:"sampleRate"`
		Channels   int `json:"channels"`
	} `json:"audio"`
	Files struct {
		Model catalogFile `json:"model"`
	} `json:"files"`
	Mirrors map[string][]string `json:"mirrors"`
}

// Catalog is the embedded Qwen3-ASR 1.7B Q8_0 entry.
func Catalog() Artifact {
	var doc catalogDoc
	if err := json.Unmarshal(catalogJSON, &doc); err != nil {
		panic("speech catalog: " + err.Error())
	}
	return Artifact{
		ID: doc.ID, Name: doc.Name, File: doc.Files.Model.Member,
		URL: doc.Files.Model.URL, SHA256: doc.Files.Model.SHA256, Size: doc.Files.Model.SizeBytes,
		Mirrors: doc.Mirrors, Runtime: doc.Runtime.Engine, Version: doc.Runtime.Version,
		Rate: doc.Audio.SampleRate, Channels: doc.Audio.Channels,
	}
}
