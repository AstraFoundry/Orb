package surface

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"log/slog"
	"net/http"
	"sync"

	"orb.local/core/domain"
	contract "orb.local/core/surface"
)

// MCPServer is a stateless Streamable HTTP handler for ACP agents. Give each
// mounted agent its own token, separate from the host's human-action token.
type MCPServer struct {
	Store   *Store
	Token   string
	AgentID domain.AgentID
	// ReviewRequested confirms a user-triggered review using trusted runtime context.
	ReviewRequested func(context.Context, Target, string) bool
	// Extra lists and calls tools served beside the surface tools.
	Extra *ToolBridge
}

type mcpRequest struct {
	ID      json.RawMessage `json:"id"`
	JSONRPC string          `json:"jsonrpc"`
	Method  string          `json:"method"`
	Params  struct {
		Name            string          `json:"name"`
		ProtocolVersion string          `json:"protocolVersion"`
		Arguments       json.RawMessage `json:"arguments"`
	} `json:"params"`
}

type mcpArguments struct {
	Target
	Topic       string                `json:"topic"`
	GoalID      domain.GoalID         `json:"goal_id"`
	CardID      string                `json:"card_id"`
	BlockID     string                `json:"block_id"`
	Title       string                `json:"title"`
	HTML        string                `json:"html"`
	Append      []string              `json:"append"`
	WritingSpec bool                  `json:"writing_spec"`
	Snapshot    uint64                `json:"snapshot"`
	XML         string                `json:"xml"`
	Patches     []contract.BlockPatch `json:"patches"`
	Text        string                `json:"text"`
	ParentID    string                `json:"parent_id"`
	Role        domain.CommentRole    `json:"role"`
	Evidence    []domain.EvidenceRef  `json:"evidence"`
}

func (s *MCPServer) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !authorized(req, s.Token) || req.Header.Get("Origin") != "" {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	if !allowMethod(w, req, http.MethodPost) {
		return
	}
	var call mcpRequest
	if err := decodeRequest(w, req, &call, false); err != nil || call.JSONRPC != "2.0" || call.Method == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32600, "message": "Invalid Request"},
		})
		return
	}
	if call.ID == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	response := map[string]any{"id": call.ID, "jsonrpc": "2.0"}
	switch call.Method {
	case "initialize":
		version := call.Params.ProtocolVersion
		switch version {
		case "2025-03-26", "2025-06-18", "2025-11-25":
		default:
			version = "2025-11-25"
		}
		response["result"] = map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": struct{}{}},
			"serverInfo":      map[string]string{"name": "orb-surface", "version": "1"},
			"instructions":    contract.Layer2MCPInstructions(),
		}
	case "ping":
		response["result"] = struct{}{}
	case "tools/list":
		tools := mcpTools()
		if s.Extra != nil {
			tools = append(tools, s.Extra.List()...)
		}
		response["result"] = map[string]any{"tools": tools}
	case "tools/call":
		data, err := s.call(req.Context(), call.Params.Name, call.Params.Arguments)
		switch call.Params.Name {
		case "orb_surface_open", "orb_surface_asset", "orb_surface_patch", "orb_surface_check", "orb_post_comment", "orb_goal_read":
			slog.InfoContext(req.Context(), "surface tool", "tool", call.Params.Name, "success", err == nil, "invalid", errors.Is(err, contract.ErrInvalid), "conflict", errors.Is(err, contract.ErrConflict))
		}
		if err != nil {
			data = mcpProblem(err)
		}
		encoded, marshalErr := json.Marshal(data)
		if marshalErr != nil {
			err = marshalErr
			encoded = []byte("{\"message\":\"Surface operation failed.\"}")
		}
		response["result"] = map[string]any{
			"isError": err != nil,
			"content": []map[string]string{{"type": "text", "text": string(encoded)}},
		}
	default:
		response["error"] = map[string]any{"code": -32601, "message": "Method not found"}
	}
	writeJSON(w, http.StatusOK, response)
}

func mcpProblem(err error) any {
	var check *CheckError
	switch {
	case errors.As(err, &check):
		return map[string]any{"issues": check.Issues, "message": "Fix the orb-check issues and retry with current block revisions."}
	case errors.Is(err, fs.ErrNotExist):
		return map[string]string{"message": "Surface not found. Open it first for the writing spec."}
	case errors.Is(err, contract.ErrInvalid), errors.Is(err, contract.ErrConflict):
		return map[string]string{"message": err.Error()}
	default:
		return map[string]string{"message": "Surface operation failed."}
	}
}

func (s *MCPServer) call(ctx context.Context, name string, raw json.RawMessage) (any, error) {
	if s.Extra != nil {
		if result, handled, err := s.Extra.Call(ctx, name, raw); handled {
			s.noteCheck(name, err)
			return result, err
		}
	}
	if s.Store == nil {
		return nil, fmt.Errorf("surface store unavailable")
	}
	var args mcpArguments
	if len(raw) != 0 {
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, fmt.Errorf("%w: invalid tool arguments: %w", contract.ErrInvalid, err)
		}
	}
	if s.Store.options.Journal != nil && args.Kind == contract.Post {
		switch name {
		case "orb_surface_patch", "orb_surface_asset", "orb_surface_check":
			return nil, fmt.Errorf("%w: work belongs on the owning goal", contract.ErrInvalid)
		case "orb_surface_open":
			if args.ID == "" {
				return nil, fmt.Errorf("%w: open a post by id", contract.ErrInvalid)
			}
		}
	}
	switch name {
	case "orb_goal_read":
		args.Kind = contract.Goal
		return s.Store.Detail(args.Target)
	case "orb_surface_open":
		return s.open(args)
	case "orb_surface_asset":
		data := []byte(args.HTML)
		digest := sha256.Sum256(data)
		name := "assets/" + hex.EncodeToString(digest[:]) + ".html"
		if err := s.Store.WriteAsset(args.Target, name, data); err != nil {
			return nil, err
		}
		if args.BlockID != "" {
			fragment := fmt.Sprintf(`<dynamic id="%s" title="%s" src="%s"/>`, html.EscapeString(args.BlockID), html.EscapeString(args.Title), name)
			doc, err := s.Store.editDocument(args.Target, nil, []string{fragment})
			if err != nil {
				return nil, err
			}
			return map[string]any{"src": name, "saved": args.BlockID, "outline": doc.Outline()}, nil
		}
		return map[string]string{"src": name}, nil
	case "orb_surface_patch":
		switch {
		case args.XML != "" && len(args.Patches) == 0 && len(args.Append) == 0:
			doc, err := s.Store.CreateDocument(args.Target, []byte(args.XML))
			return doc.Outline(), err
		case args.XML == "" && (len(args.Patches) != 0 || len(args.Append) != 0):
			doc, err := s.Store.editDocument(args.Target, args.Patches, args.Append)
			return doc.Outline(), err
		default:
			return nil, fmt.Errorf("%w: supply XML for creation or block patches for an update", contract.ErrInvalid)
		}
	case "orb_post_comment":
		return s.comment(ctx, args)
	case "orb_surface_check":
		issues, err := s.Store.Check(args.Target, []byte(args.XML))
		if err == nil && len(issues) != 0 {
			err = &CheckError{Issues: issues}
		}
		s.noteCheck(name, err)
		return map[string]any{"valid": err == nil, "issues": issues}, err
	default:
		return nil, fmt.Errorf("%w: unknown tool", contract.ErrInvalid)
	}
}

func (s *MCPServer) open(args mcpArguments) (any, error) {
	if args.ID == "" && args.Kind == contract.Post && (args.GoalID != "" || args.Topic != "") {
		target, err := s.Store.findPost(args.GoalID, args.Topic)
		if err != nil {
			return nil, err
		}
		args.Target = target
	}
	detail, err := s.Store.Detail(args.Target)
	if errors.Is(err, fs.ErrNotExist) {
		if args.GoalID != "" && args.Topic == "" && args.Kind == contract.Post {
			args.Topic = "goal:" + string(args.GoalID)
		}
		return map[string]any{"content": "missing", "target": args.Target, "writingSpec": s.Store.writingSpec(args.Kind), "goal": args.GoalID, "topic": args.Topic}, nil
	}
	if err != nil {
		return nil, err
	}
	result := map[string]any{
		"content": "existing", "target": args.Target, "outline": detail.Document.Outline(),
		"unreadComments": detail.Comments.ReadComments(args.Snapshot),
	}
	if args.WritingSpec {
		result["writingSpec"] = s.Store.writingSpec(args.Kind)
	}
	if args.BlockID != "" {
		block, ok := detail.Document.Block(args.BlockID)
		if !ok {
			return nil, fmt.Errorf("%w: block does not exist", contract.ErrInvalid)
		}
		result["block"] = block
	}
	return result, nil
}

func (s *MCPServer) comment(ctx context.Context, args mcpArguments) (any, error) {
	if args.Kind == "" {
		args.Kind = contract.Post
	}
	role := args.Role
	if role == "" {
		role = domain.CommentExecutor
	}
	if role == domain.CommentHuman {
		return nil, fmt.Errorf("%w: use an agent comment role", contract.ErrInvalid)
	}
	triggered := s.ReviewRequested != nil && s.ReviewRequested(ctx, args.Target, args.ParentID)
	if role == domain.CommentReviewer && !triggered {
		return nil, fmt.Errorf("%w: a review requires an explicit user request", contract.ErrConflict)
	}
	return s.Store.AddComment(args.Target, domain.FeedComment{
		AgentID: s.AgentID, Role: role, Text: args.Text, ParentID: args.ParentID, EvidenceRefs: args.Evidence,
	}, contract.AddCommentOptions{UserTriggered: triggered, CardID: args.CardID, BlockID: args.BlockID})
}

func topicTarget(goalID domain.GoalID, topic string) Target {
	sum := sha256.Sum256([]byte(string(goalID) + "\x00" + topic))
	return Target{Kind: contract.Post, ID: "post-" + hex.EncodeToString(sum[:16])}
}

func (s *Store) findPost(goalID domain.GoalID, topic string) (Target, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.list(contract.Post)
	if err != nil {
		return Target{}, err
	}
	return matchPost(items, goalID, topic), nil
}

func matchPost(items []Summary, goalID domain.GoalID, topic string) Target {
	for _, item := range items {
		if item.GoalID == goalID && (topic == "" || item.TopicKey == topic) {
			return item.Target
		}
	}
	// Preserve goal-only lookup of custom topics but create new cards
	// under the same key as the daemon's task delivery.
	if goalID != "" && topic == "" {
		topic = "goal:" + string(goalID)
	}
	return topicTarget(goalID, topic)
}

// ToolBridge is a set of tools listed beside the surface tools. The host
// fills it after the server is listening.
type ToolBridge struct {
	mu      sync.Mutex
	list    func() []map[string]any
	call    func(context.Context, string, json.RawMessage) (any, bool, error)
	checked func(bool)
}

func (b *ToolBridge) Set(list func() []map[string]any, call func(context.Context, string, json.RawMessage) (any, bool, error)) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.list, b.call = list, call
	b.mu.Unlock()
}

func (b *ToolBridge) SetChecked(fn func(bool)) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.checked = fn
	b.mu.Unlock()
}

func (b *ToolBridge) List() []map[string]any {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	fn := b.list
	b.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn()
}

func (b *ToolBridge) Call(ctx context.Context, name string, raw json.RawMessage) (any, bool, error) {
	if b == nil {
		return nil, false, nil
	}
	b.mu.Lock()
	fn := b.call
	b.mu.Unlock()
	if fn == nil {
		return nil, false, nil
	}
	return fn(ctx, name, raw)
}

func (s *MCPServer) noteCheck(name string, err error) {
	if name != "orb_surface_check" || s == nil || s.Extra == nil {
		return
	}
	s.Extra.mu.Lock()
	fn := s.Extra.checked
	s.Extra.mu.Unlock()
	if fn != nil {
		fn(err == nil)
	}
}

func mcpTools() []map[string]any {
	stringType := map[string]any{"type": "string"}
	arrayOf := func(item any) any { return map[string]any{"type": "array", "items": item} }
	object := func(props map[string]any, required ...string) map[string]any {
		result := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
		if len(required) != 0 {
			result["required"] = required
		}
		return result
	}
	def := func(name, description string, schema map[string]any) map[string]any {
		return map[string]any{"name": name, "description": description, "inputSchema": schema}
	}
	kind := map[string]any{"type": "string", "enum": []string{"goal", "post"}}
	integer := map[string]any{"type": "integer", "minimum": 0}
	evidence := object(map[string]any{"goalId": stringType, "sessionId": stringType, "entryStart": integer,
		"entryEnd": integer, "filePaths": arrayOf(stringType)}, "sessionId", "entryStart", "entryEnd")
	patch := object(map[string]any{"id": stringType, "revision": stringType, "xml": stringType}, "id", "revision", "xml")
	return []map[string]any{
		def("orb_goal_read", "Read Goal content and associated runtime state.", object(map[string]any{"id": stringType}, "id")),
		def("orb_surface_open", "Open by ID or Post topic and Goal. Pass the last snapshot to read only newer threads or block_id to read a specific block.", object(map[string]any{
			"kind": kind, "id": stringType, "topic": stringType, "goal_id": stringType, "snapshot": integer, "block_id": stringType, "writing_spec": map[string]string{"type": "boolean"}}, "kind")),
		def("orb_surface_asset", "Supply block_id and title to append interactive HTML directly to an existing document. Omit block_id to stage only and receive src.", object(map[string]any{"kind": kind, "id": stringType, "html": stringType, "block_id": stringType, "title": stringType}, "kind", "id", "html")),
		def("orb_surface_patch", "Create with xml or update with revision-checked patches and/or append (XML blocks with unique stable ids).", object(map[string]any{
			"kind": kind, "id": stringType, "xml": stringType, "patches": arrayOf(patch), "append": arrayOf(stringType)}, "kind", "id")),
		def("orb_post_comment", "Discuss a goal, card or article in place. For replies send only parent_id with the target and text.", object(map[string]any{"kind": kind, "card_id": stringType, "block_id": stringType,
			"id": stringType, "text": stringType, "parent_id": stringType, "role": stringType, "evidence": arrayOf(evidence)}, "id", "text")),
		def("orb_surface_check", "Run orb-check and return repair feedback before saving.", object(map[string]any{
			"kind": kind, "id": stringType, "xml": stringType}, "kind", "id", "xml")),
	}
}
