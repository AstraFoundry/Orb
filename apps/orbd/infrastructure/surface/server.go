package surface

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"orb.local/core/domain"
	"orb.local/core/editorial"
	contract "orb.local/core/surface"
)

const (
	assetCSP        = "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src 'self' data:; sandbox allow-scripts; base-uri 'none'; form-action 'none'"
	maxRequestBytes = 2*contract.MaxDocumentBytes + 64<<10
)

type Server struct {
	// OnResultOpened suppresses a pending voice update after the desktop
	// requests a full receipt. Reading the board list does not count.
	OnResultOpened func(receipt string)

	Notices func() []domain.FeedItem
	Store   *Store
	Token   string
	// Plugin serves signed plugin web entries and plugin MCP before the
	// bearer check. The signature or the plugin token is the credential.
	Plugin  http.Handler
	Context context.Context
	OnReply func(ctx context.Context, target Target, text, mentionAgent string) error
	// OnAsk carries out a feed or inheritance choice before the answer is stored.
	// handled is false when this topic is not one of those asks.
	OnAsk func(ctx context.Context, target Target, askID, value string) (handled bool, err error)
	// OnCommentAsk settles a decision that lives on a comment (ADR 014).
	// handled is false when askID is not one of those.
	OnCommentAsk func(ctx context.Context, target Target, askID, value string) (handled bool, err error)
	// OnCommentWords reads a reply in a decision thread. handled is true when
	// the words were the answer, so they are not also sent on as steering.
	OnCommentWords func(ctx context.Context, target Target, parentID, text string) (handled bool, err error)
}

// ReplyInfo identifies the persisted interaction that prompted OnReply.
type ReplyInfo struct {
	CommentID string
	ParentID  string
	Snapshot  uint64
	AskID     string
	// Review is a request for Orb to have the goal's deliverables reviewed.
	// The mention, if any, is not an address: Orb chooses the reviewer.
	Review   bool
	Delegate bool
	CardID   string
}

type replyContextKey struct{}

func ReplyInfoFromContext(ctx context.Context) (ReplyInfo, bool) {
	info, ok := ctx.Value(replyContextKey{}).(ReplyInfo)
	return info, ok
}

// WithReply attaches the interaction that prompted a surface reply.
func WithReply(ctx context.Context, info ReplyInfo) context.Context {
	return context.WithValue(ctx, replyContextKey{}, info)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !strings.HasPrefix(req.URL.Path, "/surface/") {
		http.NotFound(w, req)
		return
	}
	if s.Plugin != nil && (strings.HasPrefix(req.URL.Path, "/surface/plugin/") || strings.HasPrefix(req.URL.Path, "/surface/plugin-mcp/")) {
		s.Plugin.ServeHTTP(w, req)
		return
	}
	sandbox := s.Token != "" && req.Method == http.MethodGet && strings.HasPrefix(req.URL.Path, "/surface/sandbox/") && authorized(req, contract.SandboxToken(s.Token, req.URL.EscapedPath()))
	if !sandbox && !authorized(req, s.Token) {
		w.Header().Set("WWW-Authenticate", "Bearer")
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	if s.Store == nil {
		http.Error(w, "Unavailable", http.StatusServiceUnavailable)
		return
	}
	route := strings.Split(strings.TrimPrefix(req.URL.Path, "/surface/"), "/")
	if (route[0] == "feed" && len(route) == 2 && (route[1] == "unread" || route[1] == "stories" || route[1] == "preferences" || route[1] == "receipts")) || (route[0] == "posts" && len(route) == 3 && route[2] == "vote") {
		s.serveReader(w, req, route)
		return
	}
	switch route[0] {
	case "results":
		s.serveResult(w, req)
	case "actions":
		if allowMethod(w, req, http.MethodGet) {
			a, err := s.actions()
			if req.URL.Query().Get("compact") == "1" {
				compactResults(a.Results)
			}
			writeResult(w, http.StatusOK, a, err)
		}
	case "capabilities":
		if !allowMethod(w, req, http.MethodGet) {
			return
		}
		if s.Store.options.Journal == nil {
			writeJSON(w, http.StatusOK, map[string]int{})
			return
		}
		writeJSON(w, http.StatusOK, map[string]int{"boards": 1, "reader": 1, "readerInstructions": 1, "actions": 1})
	case "ws":
		if len(route) == 1 && allowMethod(w, req, http.MethodGet) {
			s.serveWS(w, req)
		} else if len(route) != 1 {
			http.NotFound(w, req)
		}
	case "assets", "sandbox":
		s.serveAsset(w, req, route)
	case "goals", "posts", "feed":
		s.serveCollection(w, req, route)
	case "projects":
		if len(route) == 1 && allowMethod(w, req, http.MethodGet) {
			view, err := s.Store.ProjectsView()
			writeResult(w, http.StatusOK, view, err)
		} else if len(route) != 1 {
			http.NotFound(w, req)
		}
	default:
		http.NotFound(w, req)
	}
}

func authorized(req *http.Request, token string) bool {
	provided := req.Header.Get("X-Orb-Token")
	if auth := req.Header.Get("Authorization"); auth != "" {
		scheme, value, ok := strings.Cut(auth, " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") {
			return false
		}
		provided = value
	}
	if provided == "" {
		tokenValues := req.URL.Query()["token"]
		if len(tokenValues) != 1 {
			return false
		}
		provided = tokenValues[0]
	}
	return token != "" && subtle.ConstantTimeCompare([]byte(provided), []byte(token)) == 1
}

func allowMethod(w http.ResponseWriter, req *http.Request, method string) bool {
	if req.Method != method {
		w.Header().Set("Allow", method)
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return false
	}
	return true
}

func routeKind(name string) contract.Kind {
	switch name {
	case "goals", "goal":
		return contract.Goal
	case "posts", "feed", "post":
		return contract.Post
	default:
		return ""
	}
}

func (s *Server) serveCollection(w http.ResponseWriter, req *http.Request, route []string) {
	kind := routeKind(route[0])
	if len(route) == 1 {
		if allowMethod(w, req, http.MethodGet) {
			list := s.Store.List
			if req.URL.Query().Get("archived") == "1" {
				list = s.Store.ListArchived
			}
			items, err := list(kind)
			writeResult(w, http.StatusOK, items, err)
		}
		return
	}
	target := Target{Kind: kind, ID: route[1]}
	switch {
	case kind == contract.Goal && len(route) >= 3 && (route[2] == "board" || route[2] == "commands"):
		s.serveBoard(w, req, target, route)
	case len(route) == 2 && req.Method == http.MethodDelete:
		if !sameOrigin(req) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		writeResult(w, http.StatusOK, map[string]bool{"deleted": true}, s.Store.SetDeleted(target, true))
	case len(route) == 2:
		if allowMethod(w, req, http.MethodGet) {
			detail, err := s.Store.Detail(target)
			if req.URL.Query().Get("compact") == "1" {
				compactResults(detail.Results)
			}
			writeResult(w, http.StatusOK, detail, err)
		}
	case len(route) == 3 && route[2] == "restore":
		if req.Method == http.MethodPost && sameOrigin(req) {
			writeResult(w, http.StatusOK, map[string]bool{"deleted": false}, s.Store.SetDeleted(target, false))
		} else if req.Method == http.MethodPost {
			http.Error(w, "Forbidden", http.StatusForbidden)
		} else {
			allowMethod(w, req, http.MethodPost)
		}
	case len(route) == 3 && (route[2] == "archive" || route[2] == "unarchive"):
		archived := route[2] == "archive"
		if req.Method == http.MethodPost && sameOrigin(req) {
			writeResult(w, http.StatusOK, map[string]bool{"archived": archived}, s.Store.SetArchived(target, archived))
		} else if req.Method == http.MethodPost {
			http.Error(w, "Forbidden", http.StatusForbidden)
		} else {
			allowMethod(w, req, http.MethodPost)
		}
	case len(route) == 3 && route[2] == "comments":
		if allowMethod(w, req, http.MethodPost) && sameOrigin(req) {
			s.postComment(w, req, target)
		} else if req.Method == http.MethodPost {
			http.Error(w, "Forbidden", http.StatusForbidden)
		}
	case len(route) == 3 && route[2] == "reviews":
		if allowMethod(w, req, http.MethodPost) && sameOrigin(req) {
			s.postReview(w, req, target)
		} else if req.Method == http.MethodPost {
			http.Error(w, "Forbidden", http.StatusForbidden)
		}
	case len(route) == 4 && route[2] == "answers":
		if allowMethod(w, req, http.MethodPost) && sameOrigin(req) {
			s.postAnswer(w, req, target, route[3])
		} else if req.Method == http.MethodPost {
			http.Error(w, "Forbidden", http.StatusForbidden)
		}
	default:
		http.NotFound(w, req)
	}
}

func sameOrigin(req *http.Request) bool {
	if req.Header.Get("Origin") == "" {
		return true
	}
	scheme := "http"
	if req.TLS != nil {
		scheme = "https"
	}
	origin, err := url.Parse(req.Header.Get("Origin"))
	return err == nil && origin.Scheme == scheme && strings.EqualFold(origin.Host, req.Host)
}

var mention = regexp.MustCompile("(?:^|[[:space:]])@([a-zA-Z0-9][a-zA-Z0-9_-]{0,63})\\b")

func (s *Server) postComment(w http.ResponseWriter, req *http.Request, target Target) {
	var input struct {
		SetNext        bool   `json:"setNext"`
		CardID         string `json:"cardId"`
		AnchorRevision int64  `json:"anchorRevision"`
		RequestID      string `json:"requestId"`
		Delegate       bool   `json:"delegate"`
		Text           string `json:"text"`
		ParentID       string `json:"parentId"`
		BlockID        string `json:"blockId"`
		Quote          string `json:"quote"`
		Review         bool   `json:"review"`
	}
	if err := decodeRequest(w, req, &input, true); err != nil {
		writeResult(w, 0, nil, err)
		return
	}
	if input.SetNext && (target.Kind != contract.Goal || input.Review || input.Delegate || input.RequestID == "" || input.CardID == "" || input.AnchorRevision < 1 || input.ParentID != "") {
		writeResult(w, 0, nil, contract.ErrInvalid)
		return
	}
	if target.Kind == contract.Post && input.Review {
		writeResult(w, 0, nil, contract.ErrInvalid)
		return
	}
	var commentID string
	if input.RequestID != "" {
		if !targetID.MatchString(input.RequestID) {
			writeResult(w, 0, nil, contract.ErrInvalid)
			return
		}
		commentID = "human-" + input.RequestID
	}
	var fingerprint string
	if commentID != "" {
		raw, err := json.Marshal(input)
		if err != nil {
			writeResult(w, 0, nil, err)
			return
		}
		fingerprint = fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	comment, err := s.Store.AddComment(target, domain.FeedComment{
		ID: commentID, Role: domain.CommentHuman, Text: input.Text, ParentID: input.ParentID,
	}, contract.AddCommentOptions{Intent: fingerprint, CardID: input.CardID, AnchorRevision: input.AnchorRevision, BlockID: input.BlockID, Quote: input.Quote})
	status := http.StatusCreated
	if commentID != "" && errors.Is(err, contract.ErrConflict) {
		comment, err = s.Store.retryComment(target, commentID, fingerprint)
		status = http.StatusOK
	}
	if err != nil {
		writeResult(w, 0, nil, err)
		return
	}
	if input.SetNext {
		// Both writes have deterministic identities. A lost response or restart
		// can finish a missing diff without dispatching a branch or a grant.
		err := s.Store.recordNext(target, comment, input.CardID, input.AnchorRevision)
		writeResult(w, status, comment, err)
		return
	}
	if commentID != "" {
		dispatch, e := s.Store.claimComment(target, commentID, fingerprint)
		if e != nil {
			writeResult(w, 0, nil, e)
			return
		}
		if !dispatch {
			writeJSON(w, http.StatusOK, comment)
			return
		}
	}
	// @mentions are recorded for the caller and are not a routing address.
	// Ordinary discussion has no execution authority.
	agent := ""
	if match := mention.FindStringSubmatch(input.Text); len(match) != 0 {
		agent = match[1]
	}
	if input.Review {
		s.dispatchReview(w, req, status, target, input.Text, comment)
		return
	}
	if s.OnCommentWords != nil && input.ParentID != "" {
		handled, err := s.OnCommentWords(req.Context(), target, input.ParentID, input.Text)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"saved": comment, "error": "Saved, but the answer failed."})
			return
		}
		if handled {
			writeJSON(w, status, comment)
			return
		}
	}
	req = req.WithContext(WithReply(req.Context(), ReplyInfo{Delegate: input.Delegate, CardID: input.CardID}))
	s.dispatch(w, req, status, target, input.Text, agent, comment)
}

func (s *Server) postReview(w http.ResponseWriter, req *http.Request, target Target) {
	if target.Kind != contract.Goal {
		writeResult(w, 0, nil, contract.ErrInvalid)
		return
	}
	var input struct {
		Text     string `json:"text"`
		ParentID string `json:"parentId"`
	}
	if err := decodeRequest(w, req, &input, true); err != nil {
		writeResult(w, 0, nil, err)
		return
	}
	comment, err := s.Store.AddComment(target, domain.FeedComment{
		Role: domain.CommentHuman, Text: input.Text, ParentID: input.ParentID,
	}, contract.AddCommentOptions{})
	if err != nil {
		writeResult(w, 0, nil, err)
		return
	}
	s.dispatchReview(w, req, http.StatusCreated, target, input.Text, comment)
}

func (s *Server) dispatchReview(w http.ResponseWriter, req *http.Request, status int, target Target, text string, comment contract.Comment) {
	if s.OnReply != nil {
		info := ReplyInfo{CommentID: comment.ID, ParentID: comment.ParentID, Snapshot: comment.Sequence, Review: true}
		ctx := context.WithValue(req.Context(), replyContextKey{}, info)
		// Mentions in a review request are ignored. Orb picks the reviewer.
		if err := s.OnReply(ctx, target, text, ""); err != nil {
			if e := s.Store.retryDelivery(target, comment.ID); e != nil {
				writeResult(w, 0, nil, e)
				return
			}
			writeJSON(w, http.StatusBadGateway, map[string]any{"saved": comment, "error": "Saved, but dispatch failed."})
			return
		}
	}
	writeJSON(w, status, comment)
}

func (s *Server) postAnswer(w http.ResponseWriter, req *http.Request, target Target, askID string) {
	var input struct {
		Value  string                `json:"value"`
		Status contract.AnswerStatus `json:"status"`
	}
	if err := decodeRequest(w, req, &input, true); err != nil {
		writeResult(w, 0, nil, err)
		return
	}
	if input.Status == "" {
		input.Status = contract.AnswerSubmitted
	}
	if input.Status == contract.AnswerSubmitted && s.OnCommentAsk != nil {
		handled, err := s.OnCommentAsk(req.Context(), target, askID, input.Value)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": "The action failed."})
			return
		}
		if handled {
			writeJSON(w, http.StatusOK, map[string]string{"askId": askID, "value": input.Value, "status": "settled"})
			return
		}
	}
	if input.Status == contract.AnswerSubmitted && s.OnAsk != nil {
		detail, err := s.Store.Detail(target)
		if err != nil {
			writeResult(w, 0, nil, err)
			return
		}
		if decisionTopic(detail.TopicKey) {
			if _, ok := detail.Document.AskOption(askID, input.Value); ok {
				s.answerDecision(w, req, target, detail, askID, input.Value)
				return
			}
		}
	}
	answer, changed, err := s.Store.saveAnswer(target, askID, input.Value, input.Status)
	if err != nil || !changed || answer.Status != contract.AnswerSubmitted {
		writeResult(w, http.StatusOK, answer, err)
		return
	}
	s.dispatch(w, req, http.StatusOK, target, fmt.Sprintf("Answer to %s: %s", askID, answer.Value), "", answer)
}

func decisionTopic(topic string) bool {
	return strings.HasPrefix(topic, "feed:") || strings.HasPrefix(topic, "inherit:")
}

func (s *Server) answerDecision(w http.ResponseWriter, req *http.Request, target Target, detail Detail, askID, value string) {
	current := detail.Answers[askID]
	if current.Status == contract.AnswerSettled {
		if current.Value != "" && current.Value != value {
			writeResult(w, 0, nil, fmt.Errorf("%w: the answer already left draft", contract.ErrConflict))
			return
		}
		if current.Value == "" && value != "" {
			answer, _, err := s.Store.RecordSettled(target, askID, value, "Done.")
			writeResult(w, http.StatusOK, answer, err)
			return
		}
		writeResult(w, http.StatusOK, current, nil)
		return
	}
	if current.Status == contract.AnswerSubmitted && current.Value == value {
		answer, _, err := s.Store.RecordSettled(target, askID, value, "Done.")
		writeResult(w, http.StatusOK, answer, err)
		return
	}
	handled, err := s.OnAsk(req.Context(), target, askID, value)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": "The action failed."})
		return
	}
	if !handled {
		answer, changed, err := s.Store.saveAnswer(target, askID, value, contract.AnswerSubmitted)
		if err != nil || !changed || answer.Status != contract.AnswerSubmitted {
			writeResult(w, http.StatusOK, answer, err)
			return
		}
		s.dispatch(w, req, http.StatusOK, target, fmt.Sprintf("Answer to %s: %s", askID, answer.Value), "", answer)
		return
	}
	answer, _, err := s.Store.RecordSettled(target, askID, value, "Done.")
	writeResult(w, http.StatusOK, answer, err)
}

func (s *Server) dispatch(w http.ResponseWriter, req *http.Request, status int, target Target, text, agent string, result any) {
	if s.OnReply != nil {
		var info ReplyInfo
		switch record := result.(type) {
		case contract.Comment:
			info, _ = ReplyInfoFromContext(req.Context())
			info.CommentID, info.ParentID, info.Snapshot = record.ID, record.ParentID, record.Sequence
		case contract.AskAnswer:
			info = ReplyInfo{AskID: record.AskID}
		}
		ctx := context.WithValue(req.Context(), replyContextKey{}, info)
		if err := s.OnReply(ctx, target, text, agent); err != nil {
			if info.CommentID != "" {
				if e := s.Store.retryDelivery(target, info.CommentID); e != nil {
					writeResult(w, 0, nil, e)
					return
				}
			}
			writeJSON(w, http.StatusBadGateway, map[string]any{"saved": result, "error": "Saved, but dispatch failed."})
			return
		}
	}
	writeJSON(w, status, result)
}

func (s *Server) serveAsset(w http.ResponseWriter, req *http.Request, route []string) {
	w.Header().Set("Content-Security-Policy", assetCSP)
	if len(route) < 4 || routeKind(route[1]) == "" {
		http.NotFound(w, req)
		return
	}
	if !allowMethod(w, req, http.MethodGet) {
		return
	}
	name := "assets/" + strings.Join(route[3:], "/")
	if route[0] == "sandbox" && !htmlAsset(name) {
		http.NotFound(w, req)
		return
	}
	data, err := s.Store.ReadAsset(Target{Kind: routeKind(route[1]), ID: route[2]}, name)
	if err != nil {
		writeResult(w, 0, nil, err)
		return
	}
	contentType := "application/octet-stream"
	switch strings.ToLower(path.Ext(name)) {
	case ".html", ".htm":
		if err := contract.ValidateDynamicAsset(data); err != nil {
			writeResult(w, 0, nil, err)
			return
		}
		contentType = "text/html; charset=utf-8"
	case ".png", ".gif", ".jpg", ".jpeg", ".webp", ".avif":
		contentType = http.DetectContentType(data)
		if !strings.HasPrefix(contentType, "image/") {
			contentType = "application/octet-stream"
		}
	}
	w.Header().Set("Content-Type", contentType)
	_, _ = w.Write(data)
}

func (s *Server) serveWS(w http.ResponseWriter, req *http.Request) {
	updates, unsubscribe := s.Store.subscribe()
	defer unsubscribe()
	conn, err := websocket.Accept(w, req, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	ctx, cancel := context.WithCancel(req.Context())
	defer cancel()
	if s.Context != nil {
		defer context.AfterFunc(s.Context, cancel)()
	}
	ctx = conn.CloseRead(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case update, ok := <-updates:
			if !ok {
				return
			}
			scope := req.URL.Query().Get("scope")
			if scope == "goals" && update.Kind != contract.Goal || scope == "feed" && (!s.Store.isStory(update.Target) && update.ID != "preferences" || update.Type == "document" || update.Type == "asset") || scope == "actions" && s.Store.isStory(update.Target) || scope == "actions" && update.Type != "action.updated" && update.Type != "comment" && update.Type != "answer" && update.Type != "state" && update.Type != "document" {
				continue
			}
			writeCtx, stop := context.WithTimeout(ctx, 5*time.Second)
			err := wsjson.Write(writeCtx, conn, update)
			stop()
			if err != nil {
				return
			}
		}
	}
}

func decodeRequest(w http.ResponseWriter, req *http.Request, value any, strict bool) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, req.Body, maxRequestBytes))
	if strict {
		decoder.DisallowUnknownFields()
	}
	if err := decoder.Decode(value); err != nil {
		return fmt.Errorf("%w: decode request: %w", contract.ErrInvalid, err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: send one JSON object", contract.ErrInvalid)
	}
	return nil
}

func writeResult(w http.ResponseWriter, status int, data any, err error) {
	var check *CheckError
	switch {
	case err == nil:
		writeJSON(w, status, data)
	case errors.As(err, &check):
		writeJSON(w, http.StatusUnprocessableEntity, check)
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, editorial.ErrUnavailable):
		http.Error(w, "Surface or asset not found", http.StatusNotFound)
	case errors.Is(err, contract.ErrConflict), errors.Is(err, editorial.ErrConflict):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.Is(err, contract.ErrInvalid), errors.Is(err, editorial.ErrInvalid):
		http.Error(w, err.Error(), http.StatusBadRequest)
	default:
		http.Error(w, "Surface operation failed", http.StatusInternalServerError)
	}
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
