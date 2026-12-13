package plugin

import (
	"bytes"
	"regexp"
	"strings"
	"unicode/utf8"

	"orb.local/core/domain"
)

const maxIconBytes = 64 * 1024

var (
	pngMagic = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	onAttr   = regexp.MustCompile(`(?i)\son[a-z0-9:-]+\s*=`)
	hrefAttr = regexp.MustCompile(`(?i)(?:xlink:)?href\s*=\s*["']([^"']*)["']`)
)

func iconIsFile(icon string) bool {
	lower := strings.ToLower(icon)
	return strings.Contains(icon, "/") || strings.HasSuffix(lower, ".png") || strings.HasSuffix(lower, ".svg")
}

func checkIconBytes(file string, data []byte) []domain.PluginProblem {
	if len(data) > maxIconBytes {
		return []domain.PluginProblem{problem(file, 0, "Keep the icon to 64 KB.", "Use a small PNG or an SVG without a script.")}
	}
	if bytes.HasPrefix(data, pngMagic) {
		return nil
	}
	if bytes.Contains(bytes.ToLower(data), []byte("<svg")) {
		if msg := svgScript(data); msg != "" {
			return []domain.PluginProblem{problem(file, 0, msg, "Use a PNG, or an SVG with no script, event handler, or external link.")}
		}
		return nil
	}
	return []domain.PluginProblem{problem(file, 0, "An icon file is a PNG or an SVG.", "Name an icon from Orb's set, or use one of those two files.")}
}

func svgScript(data []byte) string {
	lower := strings.ToLower(string(data))
	if strings.Contains(lower, "<script") || strings.Contains(lower, "<foreignobject") {
		return "This SVG has a script."
	}
	if onAttr.MatchString(lower) {
		return "This SVG has an event handler."
	}
	for _, match := range hrefAttr.FindAllStringSubmatch(string(data), -1) {
		target := strings.TrimSpace(match[1])
		if target == "" || strings.HasPrefix(target, "#") {
			continue
		}
		return "This SVG links outside the file."
	}
	if utf8.Valid(data) && !bytes.Contains(bytes.ToLower(data), []byte("<svg")) {
		return "This SVG is missing an svg element."
	}
	return ""
}
