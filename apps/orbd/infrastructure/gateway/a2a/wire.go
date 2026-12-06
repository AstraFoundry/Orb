package a2a

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"orb.local/core/gateway"
	"orb.local/orbd/infrastructure/gateway/internal/transport"
)

type agentCard struct {
	Name, Version, URL, PreferredTransport, ProtocolVersion string
	Capabilities                                            struct{ Streaming bool }
	DefaultInputModes                                       []string
	SupportedInterfaces                                     []agentInterface
	AdditionalInterfaces                                    []agentInterface
}

type agentInterface struct{ URL, ProtocolBinding, Transport, ProtocolVersion, Tenant string }

type binding struct {
	endpoint, version, tenant string
	streaming, legacy         bool
}

func (c agentCard) selectBinding(cardURL string) (binding, error) {
	interfaces := c.SupportedInterfaces
	if len(interfaces) == 0 {
		interfaces = append([]agentInterface{{URL: c.URL, Transport: c.PreferredTransport, ProtocolVersion: c.ProtocolVersion}}, c.AdditionalInterfaces...)
	}
	source, _ := transport.URL(cardURL)
	for _, offer := range interfaces {
		protocol := strings.ToUpper(strings.ReplaceAll(offer.ProtocolBinding+offer.Transport, "-", ""))
		if offer.URL == "" || (protocol != "" && protocol != "JSONRPC") {
			continue
		}
		dest, err := transport.URL(offer.URL)
		if err != nil || (source.Scheme == "https" && dest.Scheme != "https") {
			continue
		}
		version := offer.ProtocolVersion
		if version == "" {
			version = c.ProtocolVersion
		}
		return binding{endpoint: dest.String(), version: version, tenant: offer.Tenant, streaming: c.Capabilities.Streaming,
			legacy: len(c.SupportedInterfaces) == 0 || strings.HasPrefix(version, "0.")}, nil
	}
	return binding{}, errors.New("the Agent Card does not offer a supported JSON-RPC endpoint")
}

type rpcRequest struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      string         `json:"id"`
	Method  string         `json:"method"`
	Params  map[string]any `json:"params"`
}

type rpcResponse struct {
	ID      string
	JSONRPC string
	Result  json.RawMessage
	Error   *struct{ Code int }
}

func (r rpcResponse) result(id string) (json.RawMessage, error) {
	if r.ID != id || r.JSONRPC != "2.0" {
		return nil, errors.New("A2A returned an unrelated JSON-RPC response")
	}
	if r.Error != nil {
		return nil, fmt.Errorf("A2A JSON-RPC error %d", r.Error.Code)
	}
	if len(r.Result) == 0 || string(r.Result) == "null" {
		return nil, errors.New("A2A did not return a result")
	}
	return r.Result, nil
}

func (b binding) request(current, legacy string, params map[string]any) rpcRequest {
	method := current
	if b.legacy {
		method = legacy
	}
	if b.tenant != "" {
		params["tenant"] = b.tenant
	}
	return rpcRequest{JSONRPC: "2.0", ID: rand.Text(), Method: method, Params: params}
}

func (b binding) headers(stream bool) http.Header {
	h := make(http.Header)
	h.Set("Accept", "application/json")
	if stream {
		h.Set("Accept", "text/event-stream, application/json")
	}
	if !b.legacy && b.version != "" {
		h.Set("A2A-Version", b.version)
	}
	return h
}

func (b binding) message(text, contextID, taskID string, images [][]byte) map[string]any {
	first := map[string]any{"text": text}
	msg := map[string]any{"messageId": rand.Text(), "role": "ROLE_USER"}
	if b.legacy {
		first["kind"], msg["kind"], msg["role"] = "text", "message", "user"
	}
	parts := []map[string]any{first}
	for _, bytes := range images {
		mime, data := http.DetectContentType(bytes), base64.StdEncoding.EncodeToString(bytes)
		p := map[string]any{"raw": data, "mediaType": mime}
		if b.legacy {
			p = map[string]any{"kind": "file", "file": map[string]string{"bytes": data, "mimeType": mime}}
		}
		parts = append(parts, p)
	}
	msg["parts"] = parts
	if contextID != "" {
		msg["contextId"] = contextID
	}
	if taskID != "" {
		msg["taskId"] = taskID
	}
	return msg
}

type part struct {
	Text, URL, Raw, MediaType string
	File                      struct{ URI, Bytes, MimeType string }
}

type message struct {
	ContextID, Role string
	Parts           []part
}

type status struct {
	State   string
	Message message
}

type artifact struct {
	ArtifactID string
	Parts      []part
}

type remoteTask struct {
	ID, ContextID string
	Status        status
	History       []message
	Artifacts     []artifact
}

type packet struct {
	remoteTask
	Task           *remoteTask
	Message        *message
	Parts          []part
	TaskID         string
	StatusUpdate   *packet
	ArtifactUpdate *packet
	Artifact       *artifact
	Append         bool
}

func (a *Adapter) send(ctx context.Context, run *turn, msg map[string]any, job *remoteTask) (*message, error) {
	b := run.wire
	params := map[string]any{"message": msg}
	method := b.request("SendMessage", "message/send", params)
	if b.streaming {
		method = b.request("SendStreamingMessage", "message/stream", params)
	}
	res, err := a.http.Open(ctx, http.MethodPost, b.endpoint, b.headers(b.streaming), method)
	if err != nil {
		return nil, err
	}

	var reply *message
	consume := func(response rpcResponse) error {
		raw, err := response.result(method.ID)
		if err != nil {
			return err
		}
		reply, err = a.apply(run, job, raw)
		return err
	}
	if strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		err = transport.SSE(res.Body, func(_ string, raw []byte) (bool, error) {
			var response rpcResponse
			if err := json.Unmarshal(raw, &response); err != nil {
				return false, err
			}
			err := consume(response)
			return reply != nil || settled(job.Status.State), err
		})
		if errors.Is(err, io.ErrUnexpectedEOF) && job.ID != "" {
			err = nil
		}
	} else {
		var response rpcResponse
		err = transport.Decode(res.Body, &response)
		if err == nil {
			err = consume(response)
		}
	}
	res.Body.Close()
	if err != nil || reply != nil {
		return reply, err
	}
	if job.ID == "" {
		return nil, errors.New("A2A returned no task or message")
	}
	for !settled(job.Status.State) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(a.cfg.PollInterval):
		}
		method = b.request("GetTask", "tasks/get", map[string]any{"id": job.ID, "historyLength": 10})
		var response rpcResponse
		reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err = a.http.JSON(reqCtx, http.MethodPost, b.endpoint, b.headers(false), method, &response)
		cancel()
		if err != nil {
			return nil, err
		}
		if err := consume(response); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

func (a *Adapter) apply(run *turn, job *remoteTask, raw json.RawMessage) (*message, error) {
	var p packet
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("decode A2A result: %w", err)
	}
	if p.Message != nil {
		return p.Message, nil
	}
	if p.Parts != nil {
		return &message{Parts: p.Parts, ContextID: p.ContextID}, nil
	}
	switch {
	case p.Task != nil:
		p.remoteTask = *p.Task
	case p.StatusUpdate != nil:
		p = *p.StatusUpdate
	case p.ArtifactUpdate != nil:
		p = *p.ArtifactUpdate
	}
	id := p.ID
	if id == "" {
		id = p.TaskID
	}
	if err := a.correlate(run, job, id, p.ContextID); err != nil {
		return nil, err
	}
	if p.Status.State != "" && p.Status.State != job.Status.State {
		job.Status = p.Status
		if !settled(job.Status.State) {
			a.publish(run, gateway.Event{Kind: gateway.EvTool, ToolTitle: gateway.SafeDetail(partsText(p.Status.Message.Parts), 160), ToolState: "in_progress"})
		}
	} else if p.Status.Message.Parts != nil {
		job.Status.Message = p.Status.Message
	}
	if p.History != nil {
		job.History = p.History
	}
	if p.Artifacts != nil {
		job.Artifacts = p.Artifacts
	}
	if p.Artifact != nil {
		for i, prior := range job.Artifacts {
			if prior.ArtifactID == p.Artifact.ArtifactID {
				if p.Append {
					job.Artifacts[i].Parts = append(prior.Parts, p.Artifact.Parts...)
				} else {
					job.Artifacts[i] = *p.Artifact
				}
				return nil, nil
			}
		}
		job.Artifacts = append(job.Artifacts, *p.Artifact)
	}
	return nil, nil
}

func state(value string) string {
	return strings.TrimPrefix(strings.ReplaceAll(strings.ToLower(value), "-", "_"), "task_state_")
}

func settled(value string) bool {
	switch state(value) {
	case "completed", "failed", "canceled", "cancelled", "rejected", "input_required", "auth_required":
		return true
	}
	return false
}

func (t remoteTask) outcome(id string) gateway.Outcome {
	out := gateway.Outcome{SessionID: id, StopReason: "end_turn"}
	var texts []string
	for _, item := range append([]artifact{{Parts: t.Status.Message.Parts}}, t.Artifacts...) {
		text := partsText(item.Parts)
		if text != "" && !contains(texts, text) {
			texts = append(texts, text)
		}
		out.Artifacts = append(out.Artifacts, partsRefs(item.Parts)...)
	}
	if len(texts) == 0 {
		for i := len(t.History) - 1; i >= 0; i-- {
			if (strings.EqualFold(t.History[i].Role, "agent") || strings.EqualFold(t.History[i].Role, "ROLE_AGENT")) && partsText(t.History[i].Parts) != "" {
				texts = append(texts, partsText(t.History[i].Parts))
				break
			}
		}
	}
	out.Text = strings.Join(texts, "\n\n")
	return out
}

func partsText(parts []part) string {
	var text []string
	for _, p := range parts {
		if p.Text != "" {
			text = append(text, p.Text)
		}
	}
	return strings.Join(text, "\n")
}

func partsRefs(parts []part) []string {
	var refs []string
	for _, p := range parts {
		switch {
		case p.URL != "":
			refs = append(refs, p.URL)
		case p.File.URI != "":
			refs = append(refs, p.File.URI)
		case p.Raw != "" && p.MediaType != "":
			refs = append(refs, "data:"+p.MediaType+";base64,"+p.Raw)
		case p.File.Bytes != "" && p.File.MimeType != "":
			refs = append(refs, "data:"+p.File.MimeType+";base64,"+p.File.Bytes)
		}
	}
	return refs
}

func contains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}
