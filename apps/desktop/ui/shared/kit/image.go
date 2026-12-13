package kit

import (
	"bytes"
	"encoding/base64"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

var (
	imageMu    sync.Mutex
	imageCache = map[string]ui.ImageSource{}
)

// DataImage decodes a base64 data: URI image of PNG, JPEG, WebP or SVG
// without script, once per source; nil when it is larger than maxBytes,
// does not decode, or its bytes are not the type it claims. Connector icons
// and plugin views both come to the window this way.
func DataImage(src string, maxBytes int) ui.ImageSource {
	imageMu.Lock()
	defer imageMu.Unlock()
	if img, ok := imageCache[src]; ok {
		return img
	}
	img := decodeData(src, maxBytes)
	imageCache[src] = img
	return img
}

func decodeData(src string, maxBytes int) ui.ImageSource {
	head, payload, _ := strings.Cut(src, ",")
	if !strings.HasPrefix(head, "data:") || !strings.HasSuffix(head, ";base64") {
		return nil
	}
	if base64.StdEncoding.DecodedLen(len(payload)) > maxBytes {
		return nil
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil || len(data) == 0 {
		return nil
	}
	if !Sniff(strings.TrimSuffix(strings.TrimPrefix(head, "data:"), ";base64"), data) {
		return nil
	}
	img, err := ui.DecodeImage(data)
	if err != nil {
		return nil
	}
	return img
}

// Sniff checks the bytes are the image type they claim.
func Sniff(mime string, data []byte) bool {
	switch mime {
	case "image/png":
		return bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n"))
	case "image/jpeg", "image/jpg":
		return bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF})
	case "image/webp":
		return len(data) > 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP"
	case "image/svg+xml":
		head := strings.ToLower(string(data[:min(len(data), 512)]))
		body := strings.ToLower(string(data))
		return strings.Contains(head, "<svg") && !strings.Contains(body, "<script") && !strings.Contains(body, "foreignobject")
	}
	return false
}
