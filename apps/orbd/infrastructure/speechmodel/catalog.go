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

// Local speech.cpp 0.8.11 pinned catalog IDs.
const (
	IDQwenASR17B = "qwen3-asr-1.7b-gguf-q8"
	IDQwenASR06B = "qwen3-asr-0.6b-gguf-q8"
	IDQwenTTS06B = "qwen3-tts-0.6b-gguf-q8"
	IDQwenTTS17B = "qwen3-tts-1.7b-gguf-q8"
)

// AllCatalogs lists every pinned local speech.cpp 0.8.11 GGUF model Orb can
// install and verify (ASR and TTS). Hashes, revisions, and sizes match the
// pinned speech.cpp 0.8.11 manifest.
func AllCatalogs() []Artifact {
	mirrors := map[string][]string{"huggingface.co": {"hf-mirror.com"}}
	return []Artifact{
		Catalog(),
		{
			ID:       IDQwenASR06B,
			Name:     "Qwen3-ASR 0.6B",
			File:     "Qwen3-ASR-0.6B-Q8_0.gguf",
			URL:      "https://huggingface.co/sakasegawa/Qwen3-ASR-0.6B-GGUF/resolve/ee78f8709547f39bea3b924a16c72403826cac92/Qwen3-ASR-0.6B-Q8_0.gguf",
			SHA256:   "416e10c15b4a3d9002bd337d18fc450233fdf68502b6e10d1379d2789838afd0",
			Size:     841502336,
			Mirrors:  mirrors,
			Runtime:  "speech.cpp",
			Version:  "0.8.11",
			Rate:     16000,
			Channels: 1,
		},
		{
			ID:       IDQwenTTS06B,
			Name:     "Qwen3-TTS 0.6B",
			File:     "Qwen3-TTS-12Hz-0.6B-CustomVoice-Q8_0.gguf",
			URL:      "https://huggingface.co/sakasegawa/Qwen3-TTS-12Hz-0.6B-CustomVoice-GGUF/resolve/fd9df9364613a92a86b4137074bc281204823033/Qwen3-TTS-12Hz-0.6B-CustomVoice-Q8_0.gguf",
			SHA256:   "f606ea3981aa42762b16db9a94826d2d560eb60f0b102001618f40d5a2f78cc6",
			Size:     1213534464,
			Mirrors:  mirrors,
			Runtime:  "speech.cpp",
			Version:  "0.8.11",
			Rate:     24000,
			Channels: 1,
		},
		{
			ID:       IDQwenTTS17B,
			Name:     "Qwen3-TTS 1.7B",
			File:     "Qwen3-TTS-12Hz-1.7B-CustomVoice-Q8_0.gguf",
			URL:      "https://huggingface.co/sakasegawa/Qwen3-TTS-12Hz-1.7B-CustomVoice-GGUF/resolve/a72e6c6575d67652488cdffc1c863215a9899978/Qwen3-TTS-12Hz-1.7B-CustomVoice-Q8_0.gguf",
			SHA256:   "1bc0ef69547c003507b6536639a6080c8856382f4d0963b15d4475528330592d",
			Size:     2287780352,
			Mirrors:  mirrors,
			Runtime:  "speech.cpp",
			Version:  "0.8.11",
			Rate:     24000,
			Channels: 1,
		},
	}
}

// CatalogByID looks up one pinned speech.cpp model by ID.
func CatalogByID(id string) (Artifact, bool) {
	for _, a := range AllCatalogs() {
		if a.ID == id {
			return a, true
		}
	}
	return Artifact{}, false
}
