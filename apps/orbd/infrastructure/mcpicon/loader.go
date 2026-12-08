package mcpicon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"hash"
	"log/slog"
	"net/http"
	"sort"
	"sync"

	"orb.local/core/domain"
)

// Endpoint is one connector with the secrets needed to start it already
// filled in. Icon fetches do not use Env, Headers, or secret arguments.
type Endpoint struct {
	ID        string
	Name      string
	Transport string
	Command   string
	Args      []string
	URL       string
	Env       map[string]string
	Headers   map[string]string
}

// Registry records icons from a connector that is already connected, so
// loading icons does not spawn that server again. Detach when it closes.
type Registry struct {
	mu   sync.Mutex
	live map[string][]Declared
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{live: map[string][]Declared{}}
}

// Attach remembers icons from a live initialize. id is the connector id.
func (r *Registry) Attach(id string, icons []Declared) {
	if r == nil || id == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.live == nil {
		r.live = map[string][]Declared{}
	}
	r.live[id] = copyDeclared(icons)
}

// Detach forgets a live connection.
func (r *Registry) Detach(id string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.live, id)
}

// Get returns the icons of a live connection.
func (r *Registry) Get(id string) ([]Declared, bool) {
	if r == nil || id == "" {
		return nil, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	icons, ok := r.live[id]
	if !ok {
		return nil, false
	}
	return copyDeclared(icons), true
}

func copyDeclared(in []Declared) []Declared {
	out := append([]Declared(nil), in...)
	for i := range out {
		out[i].Sizes = append([]string(nil), in[i].Sizes...)
	}
	return out
}

// Loader reads icons when Orb starts, when a connector is added, and when
// its config changes. A server that cannot start keeps the last cached icons.
type Loader struct {
	Dir string
	Log *slog.Logger
	// Registry, when set, supplies icons for a connector that is already
	// connected. Nil means every load may start a short-lived session.
	Registry *Registry
	// HTTP is the client used to fetch icon bytes. Nil uses the default,
	// still with no cookies and no Authorization. MCP initialize uses a
	// separate client and may send the connector's own headers.
	HTTP *http.Client
	// Dial overrides initialize. Tests set it. Nil calls Initialize.
	Dial func(context.Context, Endpoint) ([]Declared, error)

	mu     sync.Mutex
	mem    map[string]memEntry
	flight map[string]*flight
}

type memEntry struct {
	fp    string
	icons []domain.Icon
}

type flight struct {
	done  chan struct{}
	icons []domain.Icon
}

// Load returns the checked icons for one connector.
func (l *Loader) Load(ctx context.Context, ep Endpoint) []domain.Icon {
	if l == nil || ep.ID == "" {
		return nil
	}
	if l.Registry != nil {
		if declared, ok := l.Registry.Get(ep.ID); ok {
			return l.finish(ctx, ep, declared)
		}
	}
	fp := fingerprint(ep)
	l.mu.Lock()
	if e, ok := l.mem[ep.ID]; ok && e.fp == fp {
		icons := cloneIcons(e.icons)
		l.mu.Unlock()
		return icons
	}
	if f, ok := l.flight[ep.ID]; ok {
		// Another load for this connector is in flight. Wait, then try again
		// so a different config does not keep that result.
		done := f.done
		l.mu.Unlock()
		<-done
		return l.Load(ctx, ep)
	}
	f := &flight{done: make(chan struct{})}
	if l.flight == nil {
		l.flight = map[string]*flight{}
	}
	l.flight[ep.ID] = f
	l.mu.Unlock()

	icons := l.probe(ctx, ep)
	f.icons = icons
	l.mu.Lock()
	if l.mem == nil {
		l.mem = map[string]memEntry{}
	}
	l.mem[ep.ID] = memEntry{fp: fp, icons: cloneIcons(icons)}
	delete(l.flight, ep.ID)
	l.mu.Unlock()
	close(f.done)
	return cloneIcons(icons)
}

func (l *Loader) probe(ctx context.Context, ep Endpoint) []domain.Icon {
	if ctx.Err() != nil {
		return l.cache().Last(ep.ID)
	}
	dial := l.Dial
	if dial == nil {
		dial = Initialize
	}
	dialCtx, cancel := context.WithTimeout(ctx, initializeTimeout)
	defer cancel()
	declared, err := dial(dialCtx, ep)
	if err != nil {
		if l.Log != nil {
			l.Log.Debug("connector icons: server did not start", "connector", ep.ID)
		}
		return l.cache().Last(ep.ID)
	}
	return l.finish(ctx, ep, declared)
}

func (l *Loader) finish(ctx context.Context, ep Endpoint, declared []Declared) []domain.Icon {
	return l.cache().Icons(ctx, ep.ID, l.source(ep), declared)
}

func (l *Loader) cache() *Cache {
	if l == nil {
		return nil
	}
	return &Cache{Dir: l.Dir, Log: l.Log}
}

func (l *Loader) source(ep Endpoint) Source {
	log := l.Log
	client := l.HTTP
	return Source{
		ID:        ep.ID,
		Transport: ep.Transport,
		ServerURL: ep.URL,
		Client:    client,
		Log:       log,
	}
}

func fingerprint(ep Endpoint) string {
	h := sha256.New()
	write := func(s string) {
		_, _ = h.Write([]byte(s))
		_, _ = h.Write([]byte{0})
	}
	write(ep.Transport)
	write(ep.Command)
	write(ep.URL)
	for _, arg := range ep.Args {
		write(arg)
	}
	writeMap(h, ep.Env)
	writeMap(h, ep.Headers)
	return hex.EncodeToString(h.Sum(nil))
}

func writeMap(h hash.Hash, values map[string]string) {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		_, _ = h.Write([]byte(key))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(values[key]))
		_, _ = h.Write([]byte{0})
	}
}
