package icons

import (
	"embed"
	"strings"

	"github.com/egoist/mygo/ui"
)

// Agent and model marks from LobeHub Icons (MIT, see agents/LICENSE), as
// published in @lobehub/icons-static-svg 1.107.0. Colored marks keep their
// brand colors and are drawn as images; monochrome marks take the ink.

//go:embed agents/*.svg
var agentFiles embed.FS

// Mark is a product's mark.
type Mark struct {
	SVG *ui.SVG
	// Color marks are drawn as they are; the others are tinted.
	Color bool
}

func agentMark(name string, color bool) Mark {
	return Mark{SVG: ui.MustParseSVG(markData(name)), Color: color}
}

func markData(name string) []byte {
	data, err := agentFiles.ReadFile("agents/" + name + ".svg")
	if err != nil {
		panic(err)
	}
	return data
}

// markFiles names each mark's file; the files ending in -color keep their
// brand colors.
var markFiles = map[string]string{
	"claude":       "claudecode-color",
	"codex":        "codex-color",
	"cursor":       "cursor",
	"opencode":     "opencode",
	"agy":          "antigravity-color",
	"kimi":         "kimi-color",
	"qwen":         "qwen-color",
	"gemini":       "geminicli-color",
	"grok":         "grok",
	"deepseek":     "deepseek-color",
	"openai":       "openai",
	"anthropic":    "claude-color",
	"qwen-model":   "qwen-color",
	"gemini-model": "gemini-color",
	"ollama":       "ollama",
	"lmstudio":     "lmstudio",
	"openrouter":   "openrouter-color",
}

var marks = func() map[string]Mark {
	m := make(map[string]Mark, len(markFiles))
	for id, file := range markFiles {
		m[id] = agentMark(file, strings.HasSuffix(file, "-color"))
	}
	return m
}()

// Source returns the SVG source of a mark by ID, for web content, and
// whether it keeps its own colors (the others are tinted with the ink).
func Source(id string) (svg []byte, color bool, ok bool) {
	file, ok := markFiles[id]
	if !ok {
		return nil, false, false
	}
	return markData(file), strings.HasSuffix(file, "-color"), true
}

// Model returns the mark of the vendor behind a model or profile name
// ("deepseek-flash", "qwen3.6-plus", "claude-sonnet-5.5", "ollama · …"),
// matched by the vendor's name in it.
func Model(name string) (Mark, bool) {
	n := strings.ToLower(name)
	for _, m := range []struct{ key, mark string }{
		{"ollama", "ollama"}, {"lm studio", "lmstudio"}, {"lmstudio", "lmstudio"}, {"openrouter", "openrouter"},
		{"deepseek", "deepseek"}, {"qwen", "qwen-model"}, {"dashscope", "qwen-model"}, {"claude", "anthropic"},
		{"anthropic", "anthropic"}, {"gemini", "gemini-model"}, {"gpt", "openai"}, {"openai", "openai"},
	} {
		if strings.Contains(n, m.key) {
			return marks[m.mark], true
		}
	}
	return Mark{}, false
}

// For returns the mark of an agent or model provider by its ID, and false
// when LobeHub has none for it.
func For(id string) (Mark, bool) {
	m, ok := marks[id]
	return m, ok
}

// Draw paints a mark into r: colored marks as they are, the others in ink.
func (m Mark) Draw(p *ui.Painter, r ui.Rect, ink ui.Color) {
	if m.Color {
		p.Image(m.SVG, r, ui.Contain)
		return
	}
	p.Icon(m.SVG, r, ink)
}

// Element builds the mark at size: an image for a colored mark, a tinted
// icon otherwise.
func (m Mark) Element(c *ui.Context, size float32, ink ui.Color) ui.Element {
	if m.Color {
		return ui.Image(c, m.SVG).Size(size, size).Fit(ui.Contain)
	}
	return ui.Icon(c, m.SVG).Size(size, size).TextColor(ink)
}
