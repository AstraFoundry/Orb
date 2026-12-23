package llm

import (
	"errors"
	"regexp"
	"strings"

	"github.com/AstraFoundry/republic"
)

// TT switch's InlineThinkState separates in-band metadata from public
// chat text. A compatible gateway can also emit a tagged, paired envelope
// with a per-response suffix. Match the same suffix across streamed parts.
// No model or user vocabulary participates in this protocol check.
var thoughtTag = regexp.MustCompile(`</?think(?::[[:alnum:]_.-]+)?>`)
var brokenEnvelope = errors.New("incomplete model envelope")

func publicChatText(raw string) (string, error) {
	var visible strings.Builder
	for {
		i := strings.Index(raw, "<think")
		if i < 0 {
			if strings.Contains(raw, "</think") {
				return "", brokenEnvelope
			}
			visible.WriteString(raw)
			return visible.String(), nil
		}
		if strings.Contains(raw[:i], "</think") {
			return "", brokenEnvelope
		}
		visible.WriteString(raw[:i])
		raw = raw[i:]
		if len(raw) > 6 && raw[6] != ':' && raw[6] != '>' {
			visible.WriteString(raw[:6])
			raw = raw[6:]
			continue
		}
		tag := thoughtTag.FindString(raw)
		if tag == "" || !strings.HasPrefix(raw, tag) {
			return "", brokenEnvelope
		}
		content, rest, ok := strings.Cut(raw[len(tag):], "</"+tag[1:])
		if !ok || thoughtTag.MatchString(content) {
			return "", brokenEnvelope
		}
		raw = rest
	}
}

// Do not send a private envelope back as visible conversation in the
// next tool round. Leave native provider metadata and tool calls intact.
func cleanChatParts(m *republic.Message) error {
	var all strings.Builder
	for _, part := range m.Parts {
		if part.Type == "text" {
			all.WriteString(part.Text)
		}
	}
	raw := all.String()
	cleaned, err := publicChatText(raw)
	if err != nil || raw == cleaned {
		return err
	}
	var out []republic.Part
	for _, part := range m.Parts {
		if part.Type != "text" {
			out = append(out, part)
			continue
		}
		if cleaned != "" {
			out = append(out, republic.Text(cleaned))
			cleaned = ""
		}
	}
	m.Parts = out
	return nil
}
