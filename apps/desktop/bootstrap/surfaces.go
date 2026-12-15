package bootstrap

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"orb.local/core/surface"
	"orb.local/desktop/ui/shared/runtime"
)

var (
	errOffline      = errors.New("Orb is connecting to its daemon.")
	errAssetInvalid = errors.New("not an asset of this surface")
)

const (
	maxSurfaceBody = 16 << 20
	maxImageBytes  = 8 << 20
)

// liveSurfaces reaches orbd's /surface routes over loopback HTTP with the
// daemon's token, and follows /surface/ws for changes. orbd keeps no pin or
// mute state yet, so delivery choices live here for the session.
type liveSurfaces struct {
	endpoint func() (baseURL, token string, ok bool)
	log      *slog.Logger
	http     *http.Client
	// ws has no timeout: it holds the update stream open.
	ws *http.Client

	mu       sync.Mutex
	delivery map[string]runtime.PostDeliveryState
}

var _ runtime.SurfaceProvider = (*liveSurfaces)(nil)

func newLiveSurfaces(endpoint func() (string, string, bool), log *slog.Logger) *liveSurfaces {
	// Loopback only: no proxy.
	transport := &http.Transport{MaxIdleConns: 4, IdleConnTimeout: 30 * time.Second}
	return &liveSurfaces{
		endpoint: endpoint, log: log,
		http:     &http.Client{Transport: transport, Timeout: 15 * time.Second},
		ws:       &http.Client{Transport: transport},
		delivery: map[string]runtime.PostDeliveryState{},
	}
}

func collection(kind surface.Kind) (string, error) {
	switch kind {
	case surface.Post:
		return "posts", nil
	case surface.Goal:
		return "goals", nil
	}
	return "", fmt.Errorf("%w: surface kind %q", surface.ErrInvalid, kind)
}

func surfacePath(kind surface.Kind, id string, rest ...string) (string, error) {
	c, err := collection(kind)
	if err != nil {
		return "", err
	}
	if id == "" {
		return "", fmt.Errorf("%w: empty surface ID", surface.ErrInvalid)
	}
	p := "/surface/" + c + "/" + url.PathEscape(id)
	for _, r := range rest {
		p += "/" + url.PathEscape(r)
	}
	return p, nil
}

// do sends one request. The token goes in the Authorization header, never
// in the URL, so errors that quote the URL carry no secret.
func (s *liveSurfaces) do(method, p string, body, out any) error {
	base, token, ok := s.endpoint()
	if !ok {
		return errOffline
	}
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode surface request: %w", err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, base+p, reader)
	if err != nil {
		return fmt.Errorf("build surface request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := s.http
	if strings.HasSuffix(p, "/comments") {
		client = &http.Client{Transport: s.http.Transport, Timeout: 90 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("reach orbd surfaces: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusConflict:
		return surface.ErrConflict
	case resp.StatusCode == http.StatusBadGateway:
		return runtime.ErrNotDelivered
	case resp.StatusCode == http.StatusNotFound:
		return fmt.Errorf("%s %s: %w", method, p, fs.ErrNotExist)
	case resp.StatusCode >= 300:
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("%s %s: %s: %s", method, p, resp.Status, strings.TrimSpace(string(msg)))
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxSurfaceBody)).Decode(out); err != nil {
		return fmt.Errorf("decode %s: %w", p, err)
	}
	return nil
}

func (s *liveSurfaces) ListPosts() ([]runtime.SurfaceSummary, error) {
	var out []runtime.SurfaceSummary
	return out, s.do(http.MethodGet, "/surface/posts", nil, &out)
}

func (s *liveSurfaces) ListGoals() ([]runtime.SurfaceSummary, error) {
	var out []runtime.SurfaceSummary
	return out, s.do(http.MethodGet, "/surface/goals", nil, &out)
}

// ListProjects returns the projects, each goal's filing and the tags in use.
func (s *liveSurfaces) ListProjects() (runtime.Projects, error) {
	var out runtime.Projects
	return out, s.do(http.MethodGet, "/surface/projects", nil, &out)
}

var _ runtime.ProjectSource = (*liveSurfaces)(nil)

// ListArchived returns only the posts or goals the user archived.
func (s *liveSurfaces) ListArchived(kind surface.Kind) ([]runtime.SurfaceSummary, error) {
	c, err := collection(kind)
	if err != nil {
		return nil, err
	}
	var out []runtime.SurfaceSummary
	return out, s.do(http.MethodGet, "/surface/"+c+"?archived=1", nil, &out)
}

func (s *liveSurfaces) GetDetail(kind surface.Kind, id string) (runtime.SurfaceDetail, error) {
	var d runtime.SurfaceDetail
	p, err := surfacePath(kind, id)
	if err != nil {
		return d, err
	}
	if kind == surface.Goal {
		p += "?compact=1"
	}
	if err := s.do(http.MethodGet, p, nil, &d); err != nil {
		return d, err
	}
	if kind == surface.Post {
		s.mu.Lock()
		choice, ok := s.delivery[id]
		s.mu.Unlock()
		if ok {
			if d.Delivery != nil {
				choice.SpokenAt = d.Delivery.SpokenAt
			}
			d.Delivery = &choice
		}
	}
	return d, nil
}

func (s *liveSurfaces) PostComment(kind surface.Kind, id, text, parentID, blockID, quote string) error {
	p, err := surfacePath(kind, id, "comments")
	if err != nil {
		return err
	}
	body := struct {
		Text     string `json:"text"`
		ParentID string `json:"parentId"`
		BlockID  string `json:"blockId"`
		Quote    string `json:"quote"`
	}{text, parentID, blockID, quote}
	return s.do(http.MethodPost, p, body, nil)
}

func (s *liveSurfaces) PostAnswer(kind surface.Kind, id, askID, value string) error {
	p, err := surfacePath(kind, id, "answers", askID)
	if err != nil {
		return err
	}
	body := struct {
		Value string `json:"value"`
	}{value}
	return s.do(http.MethodPost, p, body, nil)
}

// AskReview posts the user's review request to orbd's reviews route: it
// saves the request as the user's comment and asks Orb's superagent to have
// the work reviewed; Orb picks the reviewer.
func (s *liveSurfaces) AskReview(kind surface.Kind, id, parentID, text string) error {
	p, err := surfacePath(kind, id, "reviews")
	if err != nil {
		return err
	}
	body := struct {
		Text     string `json:"text"`
		ParentID string `json:"parentId"`
	}{text, parentID}
	return s.do(http.MethodPost, p, body, nil)
}

func (s *liveSurfaces) SetDelivery(id string, pinned, muted bool) error {
	s.mu.Lock()
	s.delivery[id] = runtime.PostDeliveryState{Pinned: pinned, Muted: muted}
	s.mu.Unlock()
	return nil
}

// SetDeleted soft-deletes a post or goal on orbd, or restores it. The
// document stays on disk; list routes omit a deleted item.
func (s *liveSurfaces) SetDeleted(kind surface.Kind, id string, deleted bool) error {
	if deleted {
		p, err := surfacePath(kind, id)
		if err != nil {
			return err
		}
		return s.do(http.MethodDelete, p, nil, nil)
	}
	p, err := surfacePath(kind, id, "restore")
	if err != nil {
		return err
	}
	return s.do(http.MethodPost, p, struct{}{}, nil)
}

// SetArchived archives a post or goal on orbd, or unarchives it.
func (s *liveSurfaces) SetArchived(kind surface.Kind, id string, archived bool) error {
	action := "unarchive"
	if archived {
		action = "archive"
	}
	p, err := surfacePath(kind, id, action)
	if err != nil {
		return err
	}
	return s.do(http.MethodPost, p, struct{}{}, nil)
}

// Watch follows /surface/ws, reconnecting as the daemon comes and goes. Each
// connection starts with a call for the zero target: what changed while
// disconnected is unknown, so everything reloads.
func (s *liveSurfaces) Watch(fn func(runtime.SurfaceTarget)) (stop func()) {
	return s.watchScope("", func(u surfaceUpdateEvent) { fn(u.SurfaceTarget) })
}

type surfaceUpdateEvent struct {
	runtime.SurfaceTarget
	Type     string `json:"type"`
	Title    string `json:"title"`
	Revision int64  `json:"revision"`
}

func (s *liveSurfaces) watchScope(scope string, fn func(surfaceUpdateEvent)) func() {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		wait := time.Second
		for ctx.Err() == nil {
			connected, err := s.follow(ctx, scope, fn)
			if connected {
				wait = time.Second
			}
			if err != nil && ctx.Err() == nil && !errors.Is(err, errOffline) {
				s.log.Debug("surface updates interrupted", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			wait = min(wait*2, 5*time.Second)
		}
	}()
	return cancel
}

func (s *liveSurfaces) follow(ctx context.Context, scope string, fn func(surfaceUpdateEvent)) (connected bool, err error) {
	base, token, ok := s.endpoint()
	if !ok {
		return false, errOffline
	}
	path := "/surface/ws"
	if scope != "" {
		path += "?scope=" + scope
	}
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(base, "http")+path, &websocket.DialOptions{
		HTTPClient: s.ws,
		HTTPHeader: http.Header{"Authorization": {"Bearer " + token}},
	})
	if err != nil {
		return false, fmt.Errorf("subscribe to surface updates: %w", err)
	}
	defer conn.CloseNow()
	fn(surfaceUpdateEvent{})
	for {
		var update surfaceUpdateEvent
		if err := wsjson.Read(ctx, conn, &update); err != nil {
			return true, err
		}
		fn(update)
	}
}

// PluginURL turns a plugin web entry's path, as orbd signed it in
// State.Views, into a URL on orbd's loopback surface server. The path
// carries its own signature; the host token never goes into it.
func (s *liveSurfaces) PluginURL(p string) (string, bool) {
	if !strings.HasPrefix(p, "/surface/plugin/") || strings.Contains(p, "..") || strings.Contains(p, "token=") {
		return "", false
	}
	base, _, ok := s.endpoint()
	if !ok {
		return "", false
	}
	return base + p, true
}

// AssetURL returns a URL the feed shell can show an asset of a surface at:
// an image inline as a data URL, a dynamic HTML asset at orbd's sandbox
// route, which serves it with a strict CSP into a sandboxed iframe. The
// iframe receives only a signature for this asset, never the host secret.
func (s *liveSurfaces) AssetURL(kind surface.Kind, id, src string) (string, error) {
	name, ok := strings.CutPrefix(src, "assets/")
	if !ok || name == "" || path.Clean(name) != name || strings.HasPrefix(name, "../") {
		return "", errAssetInvalid
	}
	segments := strings.Split(name, "/")
	dynamic := false
	switch strings.ToLower(path.Ext(name)) {
	case ".html", ".htm":
		dynamic = true
	}
	if dynamic {
		p, err := surfacePath(kind, id)
		if err != nil {
			return "", err
		}
		base, token, ok := s.endpoint()
		if !ok {
			return "", errOffline
		}
		p = strings.Replace(p, "/surface/", "/surface/sandbox/", 1)
		for _, seg := range segments {
			p += "/" + url.PathEscape(seg)
		}
		return base + p + "?token=" + surface.SandboxToken(token, p), nil
	}
	data, contentType, err := s.image(kind, id, segments)
	if err != nil {
		return "", err
	}
	return "data:" + contentType + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

func (s *liveSurfaces) image(kind surface.Kind, id string, segments []string) ([]byte, string, error) {
	p, err := surfacePath(kind, id)
	if err != nil {
		return nil, "", err
	}
	p = strings.Replace(p, "/surface/", "/surface/assets/", 1)
	for _, seg := range segments {
		p += "/" + url.PathEscape(seg)
	}
	base, token, ok := s.endpoint()
	if !ok {
		return nil, "", errOffline
	}
	req, err := http.NewRequest(http.MethodGet, base+p, nil)
	if err != nil {
		return nil, "", fmt.Errorf("build asset request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	client := s.http
	if strings.HasSuffix(p, "/comments") {
		client = &http.Client{Transport: s.http.Transport, Timeout: 90 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("reach orbd assets: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("GET %s: %s", p, resp.Status)
	}
	contentType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if !strings.HasPrefix(contentType, "image/") {
		return nil, "", errAssetInvalid
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("read asset: %w", err)
	}
	if len(data) > maxImageBytes {
		return nil, "", fmt.Errorf("asset exceeds %d bytes", maxImageBytes)
	}
	return data, contentType, nil
}
