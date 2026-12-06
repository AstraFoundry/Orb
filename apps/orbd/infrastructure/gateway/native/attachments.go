package native

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"orb.local/core/gateway"
)

func (q *Qwen) promptBlocks(ctx context.Context, run *turn, work gateway.Work, caps capabilities) ([]any, error) {
	blocks := []any{map[string]string{"type": "text", "text": gateway.Instruction(work)}}
	if len(work.Images) != 0 && !caps.has("session_attachments") {
		return nil, gateway.ErrUnsupported
	}
	for _, image := range work.Images {
		reference, err := q.uploadImage(ctx, run, image)
		if err != nil {
			return nil, err
		}
		blocks = append(blocks, reference)
	}
	return blocks, nil
}

func (q *Qwen) uploadImage(ctx context.Context, run *turn, image []byte) (json.RawMessage, error) {
	if len(image) == 0 || len(image) > 8<<20 {
		return nil, errors.New("Qwen Serve attachments must be between 1 byte and 8 MiB")
	}
	mime := http.DetectContentType(image)
	if !strings.HasPrefix(mime, "image/") {
		return nil, errors.New("Qwen Serve received an invalid image")
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	headers := clientHeaders(run.clientID)
	headers.Set("Content-Type", mime)
	endpoint := q.base + sessionPath(run.remoteID, "/attachments") + "?name=" + url.QueryEscape("orb-image."+strings.TrimPrefix(mime, "image/"))
	var reference json.RawMessage
	if err := q.http.Upload(ctx, endpoint, headers, image, &reference); err != nil {
		return nil, err
	}
	var block struct{ Type string }
	if json.Unmarshal(reference, &block) != nil || block.Type == "" {
		return nil, errors.New("Qwen Serve returned an invalid attachment reference")
	}
	return reference, nil
}
