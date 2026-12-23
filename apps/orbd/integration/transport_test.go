//go:build darwin && cgo

package integration

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"orb.local/core/llm"
)

// Only the isolated synthetic driver uses this observer. Older signed
// daemons ignore SendReasoningEffort. Inject just that transport parameter
// for a matched comparison. Never forward headers, follow redirects, or
// retain messages, tool arguments, generated text, or reasoning.
func observeTrial(t *testing.T, profile *llm.Profile, out string) func() {
	if os.Getenv("ORB_TRIAL_AUDIT") != "1" {
		return func() {}
	}
	if profile.ID != "local" || profile.KeyRef != "" || !profile.SendReasoningEffort || profile.Reasoning {
		t.Fatal("audit requires a local profile with effort disabled")
	}
	dst := strings.TrimRight(profile.BaseURL, "/") + "/chat/completions"
	model, err := json.Marshal(profile.Model)
	check(t, err)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	log, err := os.OpenFile(filepath.Join(out, "transport.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	check(t, err)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "" {
			w.WriteHeader(403)
			return
		}
		var body map[string]json.RawMessage
		if json.NewDecoder(io.LimitReader(r.Body, 16<<20)).Decode(&body) != nil || !bytes.Equal(body["model"], model) {
			w.WriteHeader(400)
			return
		}
		start := time.Now()
		rec := map[string]any{"start": start, "injected": body["reasoning_effort"] == nil, "required": string(body["tool_choice"]) == `"required"`, "budget": body["max_tokens"]}
		defer func() {
			rec["ms"] = time.Since(start).Milliseconds()
			if err := json.NewEncoder(log).Encode(rec); err != nil {
				t.Error(err)
			}
		}()
		if body["reasoning_effort"] == nil {
			body["reasoning_effort"] = json.RawMessage(`"none"`)
		}
		if string(body["reasoning_effort"]) != `"none"` {
			w.WriteHeader(400)
			return
		}
		var tools []struct {
			Function struct {
				Name       string
				Parameters struct{ Properties map[string]json.RawMessage }
			}
		}
		json.Unmarshal(body["tools"], &tools)
		if len(tools) == 1 {
			rec["tool"] = tools[0].Function.Name
		}
		if len(tools) == 0 {
			auditHistoryReadout(rec, body["messages"])
		}
		data, err := json.Marshal(body)
		if err != nil {
			w.WriteHeader(400)
			return
		}
		req, err := http.NewRequestWithContext(r.Context(), "POST", dst, bytes.NewReader(data))
		if err != nil {
			w.WriteHeader(400)
			return
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			w.WriteHeader(502)
			return
		}
		defer resp.Body.Close()
		rec["status"] = resp.StatusCode
		w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
		w.WriteHeader(resp.StatusCode)
		var args strings.Builder
		defer func() {
			if len(tools) == 1 && args.Len() != 0 {
				props := tools[0].Function.Parameters.Properties
				rec["shape"] = proposalShape(props, args.String())
				auditChoices(rec, props, args.String())
			}
		}()
		reader := bufio.NewReader(resp.Body)
		for {
			line, err := reader.ReadBytes('\n')
			if len(line) > 0 {
				if bytes.HasPrefix(line, []byte("data:")) {
					var chunk struct {
						Choices []struct {
							Finish string `json:"finish_reason"`
							Delta  struct {
								Calls []struct {
									Function struct{ Name, Arguments string }
								} `json:"tool_calls"`
							}
						}
					}
					if json.Unmarshal(line[5:], &chunk) == nil {
						for _, choice := range chunk.Choices {
							if choice.Finish != "" {
								rec["finish"] = choice.Finish
							}
							for _, call := range choice.Delta.Calls {
								if args.Len() < 8192 {
									args.WriteString(call.Function.Arguments)
								}
								if call.Function.Name != "" {
									rec["called"] = true
								}
							}
						}
					}
				}
				if _, writeErr := w.Write(line); writeErr != nil {
					return
				}
				if len(bytes.TrimSpace(line)) == 0 {
					w.(http.Flusher).Flush()
				}
			}
			if err != nil {
				return
			}
		}
	}))
	profile.BaseURL = srv.URL + "/v1"
	return func() { srv.Close(); check(t, log.Close()) }
}

// Report only schema field names and type/enum checks. Model-generated
// values and unknown keys never enter the evidence log.
func proposalShape(props map[string]json.RawMessage, args string) map[string]string {
	var object map[string]json.RawMessage
	shape := map[string]string{}
	if json.Unmarshal([]byte(args), &object) != nil || object == nil {
		return map[string]string{"_": "invalid"}
	}
	for name, raw := range object {
		schema, ok := props[name]
		if !ok {
			shape["_"] = "extra"
			continue
		}
		var spec struct {
			Type string
			Enum []json.RawMessage
		}
		if json.Unmarshal(schema, &spec) != nil {
			continue
		}
		var val any
		json.Unmarshal(raw, &val)
		kind := "null"
		switch val.(type) {
		case string:
			kind = "string"
		case float64:
			kind = "number"
		case []any:
			kind = "array"
		case map[string]any:
			kind = "object"
		case bool:
			kind = "boolean"
		}
		if len(spec.Enum) > 0 && !slices.ContainsFunc(spec.Enum, func(e json.RawMessage) bool { return bytes.Equal(e, raw) }) {
			kind += ":outside_enum"
		}
		shape[name] = kind
	}
	return shape
}

func TestProposalShapeDoesNotRetainValuesOrUnknownFields(t *testing.T) {
	shape := proposalShape(map[string]json.RawMessage{"choice": json.RawMessage(`{"enum":["one"]}`), "amount": json.RawMessage(`{}`)}, `{"choice":"sensitive","sensitive":true,"amount":9}`)
	b, err := json.Marshal(shape)
	check(t, err)
	if bytes.Contains(b, []byte("sensitive")) || shape["choice"] != "string:outside_enum" || shape["amount"] != "number" || shape["_"] != "extra" {
		t.Fatal("unexpected schema diagnostics")
	}
}

func TestTrialObserverDoesNotAlterScopeOrLogData(t *testing.T) {
	t.Setenv("ORB_TRIAL_AUDIT", "1")
	out := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["reasoning_effort"] != "none" || body["model"] != "example" || body["tool_choice"] != "required" || body["max_tokens"] != float64(80) || r.Header.Get("Authorization") != "" || r.URL.Path != "/v1/chat/completions" {
			t.Error("unexpected forwarded parameters")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: "+`{"choices":[{"delta":{"content":"hidden-synthetic","tool_calls":[{"function":{"name":"move","arguments":"{\"cell\":\"hidden-synthetic\"}"}}]},"finish_reason":"tool_calls"}]}`+"\n\n")
	}))
	defer srv.Close()
	p := llm.Profile{ID: "local", BaseURL: srv.URL + "/v1", Model: "example", SendReasoningEffort: true}
	stop := observeTrial(t, &p, out)
	for _, tc := range []struct {
		auth, effort string
		want         int
	}{
		{"", "", 200}, {"", `,"reasoning_effort":"none"`, 200}, {"", `,"reasoning_effort":"high"`, 400}, {"unexpected", "", 403},
	} {
		raw := `{"model":"example","messages":[{"role":"user","content":"hidden-synthetic"}],"tools":[{"function":{"name":"move","parameters":{"properties":{"cell":{"type":"string"}}}}}],"max_tokens":80,"tool_choice":"required"` + tc.effort + "}"
		req, err := http.NewRequest("POST", p.BaseURL+"/chat/completions", strings.NewReader(raw))
		check(t, err)
		if tc.auth != "" {
			req.Header.Set("Authorization", tc.auth)
		}
		resp, err := srv.Client().Do(req)
		check(t, err)
		_, err = io.Copy(io.Discard, resp.Body)
		check(t, resp.Body.Close())
		check(t, err)
		if resp.StatusCode != tc.want {
			t.Error(resp.StatusCode)
		}
	}
	stop()
	data, err := os.ReadFile(filepath.Join(out, "transport.jsonl"))
	check(t, err)
	if bytes.Contains(data, []byte("hidden-synthetic")) || bytes.Count(data, []byte(`"called":true`)) != 2 || bytes.Count(data, []byte(`"injected":true`)) != 1 {
		t.Fatal("observer altered or exposed content")
	}
}

// Record only closed, schema-defined verdicts. Never copy free-form
// targets, evidence, user text or provider arguments to the observer log.
func auditChoices(rec map[string]any, props map[string]json.RawMessage, args string) {
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(args), &fields) != nil {
		return
	}
	for _, k := range []string{"mode", "decision", "reference", "order", "source"} {
		var spec struct{ Enum []string }
		var v string
		if json.Unmarshal(props[k], &spec) == nil && json.Unmarshal(fields[k], &v) == nil && slices.Contains(spec.Enum, v) {
			rec[k] = v
		}
	}
}

// Synthetic fixture oracle only. Test whether the expected historical
// answer reached the readout model, independently of its final answer.
func auditHistoryReadout(rec map[string]any, messages json.RawMessage) {
	var list []struct{ Role, Content string }
	if json.Unmarshal(messages, &list) != nil || len(list) == 0 || list[len(list)-1].Role != "user" {
		return
	}
	var data struct {
		Current   string `json:"current_request"`
		Operation string
		Receipt   struct {
			Turns []struct{ Speaker, Excerpt string }
		}
	}
	if json.Unmarshal([]byte(list[len(list)-1].Content), &data) != nil || data.Operation != "search" {
		return
	}
	for _, tc := range []scenario{archive, recallCase, memoryCase} {
		for _, tr := range tc.turns {
			if tr.request != data.Current || tr.effect == "" {
				continue
			}
			rec["history_hits"] = len(data.Receipt.Turns)
			rec["expected_in_user_excerpt"] = slices.ContainsFunc(data.Receipt.Turns, func(hit struct{ Speaker, Excerpt string }) bool {
				return hit.Speaker == "user" && strings.Contains(strings.ToLower(hit.Excerpt), strings.ToLower(tr.effect))
			})
			return
		}
	}
}
func TestAuditDistinguishesMissingEvidenceFromBadReadout(t *testing.T) {
	for _, speaker := range []string{"user", "orb"} {
		rec := map[string]any{}
		tr := archive.turns[8]
		input, _ := json.Marshal(map[string]any{"operation": "search", "current_request": tr.request, "receipt": map[string]any{"turns": []any{map[string]string{"speaker": speaker, "excerpt": tr.effect}}}})
		raw, _ := json.Marshal([]map[string]string{{"role": "user", "content": string(input)}})
		auditHistoryReadout(rec, raw)
		auditChoices(rec, map[string]json.RawMessage{"mode": json.RawMessage(`{"enum":["conversation"]}`), "decision": json.RawMessage(`{"enum":["release"]}`)}, `{"mode":"conversation","decision":"secret"}`)
		if rec["history_hits"] != 1 || rec["expected_in_user_excerpt"] != (speaker == "user") || rec["mode"] != "conversation" || len(rec) != 3 {
			t.Fatal(rec)
		}
	}
}
