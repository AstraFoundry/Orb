// Package wire shares HTTP and SSE framing across model adapters. Each adapter
// owns stream completion and provider-specific request encoding.
package wire

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"orb.local/core/llm"
)

type Secrets interface {
	Lookup(context.Context, string) (string, error)
}

type Client struct {
	HTTP    *http.Client
	Secrets Secrets
}

func Endpoint(base, fallback, defaultPath, suffix string) (*url.URL, error) {
	if base == "" {
		base = fallback
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("invalid model base URL")
	}
	path := strings.TrimRight(u.Path, "/")
	if path == "" {
		path = defaultPath
	}
	if !strings.HasSuffix(path, suffix) {
		path += suffix
	}
	u.Path, u.RawPath = path, ""
	return u, nil
}

type Decode func(io.Reader, func(llm.Delta) bool) error

func (c Client) Stream(ctx context.Context, profile llm.Profile, endpoint *url.URL, headers http.Header, keyHeader string, payload any, decode Decode) (<-chan llm.Delta, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode model request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("could not create model request")
	}
	if headers != nil {
		req.Header = headers.Clone()
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if profile.KeyRef != "" {
		if c.Secrets == nil {
			return nil, errors.New("the model credential store is unavailable")
		}
		key, err := c.Secrets.Lookup(ctx, profile.KeyRef)
		if err != nil {
			return nil, fmt.Errorf("read model credential: %w", err)
		}
		key = strings.TrimSpace(key)
		if key == "" || strings.ContainsAny(key, "\r\n") {
			return nil, errors.New("the model credential is invalid")
		}
		if keyHeader == "Authorization" {
			key = "Bearer " + key
		}
		req.Header.Set(keyHeader, key)
	}
	client := http.DefaultClient
	if c.HTTP != nil {
		client = c.HTTP
	}
	// Preserve the configured transport and timeouts; prevent redirects from
	// sending API keys to a different URL.
	explicit := *client
	explicit.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := explicit.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var httpError *url.Error
		if errors.As(err, &httpError) && httpError.Timeout() {
			return nil, context.DeadlineExceeded
		}
		return nil, errors.New("could not connect to the model endpoint")
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("model endpoint returned HTTP %d", resp.StatusCode)
	}
	out := make(chan llm.Delta, 16)
	go func() {
		defer close(out)
		defer resp.Body.Close()
		emit := func(delta llm.Delta) bool {
			select {
			case out <- delta:
				return true
			case <-ctx.Done():
				return false
			}
		}
		if err := decode(resp.Body, emit); err != nil && ctx.Err() == nil {
			emit(llm.Delta{Err: err})
		}
	}()
	return out, nil
}

// SSE reads complete data events, including multiline data and a final event
// without a blank line. A decoder must recognize its own terminal marker.
func SSE(reader io.Reader, receive func([]byte) (bool, error)) error {
	const maxEvent = 2 << 20
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 8192), maxEvent)
	var data bytes.Buffer
	for scanner.Scan() {
		field, value, _ := strings.Cut(scanner.Text(), ":")
		switch field {
		case "data":
			value = strings.TrimPrefix(value, " ")
			if data.Len()+len(value)+1 > maxEvent {
				return errors.New("model stream event exceeded its size limit")
			}
			data.WriteString(value)
			data.WriteByte('\n')
		case "":
			if scanner.Text() != "" || data.Len() == 0 {
				continue
			}
			done, err := receive(bytes.TrimSpace(data.Bytes()))
			data.Reset()
			if done || err != nil {
				return err
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return errors.New("could not read the model stream")
	}
	if data.Len() != 0 {
		done, err := receive(bytes.TrimSpace(data.Bytes()))
		if done || err != nil {
			return err
		}
	}
	return errors.New("model stream ended before completion")
}

func Image(data []byte) (mime, encoded string, err error) {
	mime = http.DetectContentType(data)
	if mime != "image/png" && mime != "image/jpeg" {
		return "", "", errors.New("model images must be PNG or JPEG")
	}
	return mime, base64.StdEncoding.EncodeToString(data), nil
}

func Object(arguments string) (json.RawMessage, error) {
	raw := json.RawMessage(strings.TrimSpace(arguments))
	if len(raw) == 0 {
		return json.RawMessage("{}"), nil
	}
	if raw[0] != '{' || !json.Valid(raw) {
		return nil, errors.New("model tool arguments must be a JSON object")
	}
	return raw, nil
}
