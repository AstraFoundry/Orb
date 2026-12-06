// Package transport contains the HTTP and SSE plumbing shared by the remote
// gateway adapters. Protocol-specific envelopes stay in their adapters.
package transport

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const MaxBody = 16 << 20

type Headers func(context.Context) (http.Header, error)

type Client struct {
	HTTP    *http.Client
	Headers Headers
}

type StatusError int

func (e StatusError) Error() string { return fmt.Sprintf("agent HTTP status %d", e) }

func URL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Fragment != "" {
		return nil, errors.New("agent endpoint must be an absolute HTTP URL without credentials")
	}
	return u, nil
}

func (c Client) Open(ctx context.Context, method, endpoint string, headers http.Header, payload any) (*http.Response, error) {
	if payload == nil {
		return c.open(ctx, method, endpoint, headers, nil)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode agent request: %w", err)
	}
	if headers == nil {
		headers = make(http.Header)
	} else {
		headers = headers.Clone()
	}
	headers.Set("Content-Type", "application/json")
	return c.open(ctx, method, endpoint, headers, bytes.NewReader(raw))
}

func (c Client) Upload(ctx context.Context, endpoint string, headers http.Header, data []byte, result any) error {
	res, err := c.open(ctx, http.MethodPost, endpoint, headers, bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return Decode(res.Body, result)
}

func (c Client) open(ctx context.Context, method, endpoint string, headers http.Header, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, fmt.Errorf("create agent request: %w", err)
	}
	if c.Headers != nil {
		supplied, err := c.Headers(ctx)
		if err != nil {
			return nil, fmt.Errorf("read agent credentials: %w", err)
		}
		if supplied != nil {
			req.Header = supplied.Clone()
		}
	}
	for name, values := range headers {
		req.Header[name] = append([]string(nil), values...)
	}
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	// Agent credentials and prompts are scoped to the configured endpoint.
	httpClient := *client
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := httpClient.Do(req)
	if err != nil {
		// Keep URL query parameters and transport details out of public errors.
		var requestErr *url.Error
		if errors.As(err, &requestErr) {
			err = requestErr.Err
		}
		return nil, fmt.Errorf("connect to agent: %w", err)
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		res.Body.Close()
		return nil, StatusError(res.StatusCode)
	}
	return res, nil
}

func (c Client) JSON(ctx context.Context, method, endpoint string, headers http.Header, payload, result any) error {
	res, err := c.Open(ctx, method, endpoint, headers, payload)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if result == nil {
		return nil
	}
	return Decode(res.Body, result)
}

func Decode(body io.Reader, result any) error {
	if err := json.NewDecoder(io.LimitReader(body, MaxBody)).Decode(result); err != nil {
		return fmt.Errorf("decode agent response: %w", err)
	}
	return nil
}

// SSE decodes complete data events and keeps the independently supplied SSE ID.
func SSE(body io.Reader, visit func(id string, data []byte) (done bool, err error)) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 4096), MaxBody)
	var data bytes.Buffer
	var id string
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if data.Len() > 0 {
				done, err := visit(id, data.Bytes()[:data.Len()-1])
				if done || err != nil {
					return err
				}
			}
			data.Reset()
			id = ""
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "id":
			id = value
		case "data":
			if data.Len()+len(value)+1 > MaxBody {
				return errors.New("agent event exceeds the size limit")
			}
			data.WriteString(value)
			data.WriteByte('\n')
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read agent event stream: %w", err)
	}
	return io.ErrUnexpectedEOF
}
