package borrow

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"orb.local/core/domain"
	"orb.local/orbd/infrastructure/keychain"
	"orb.local/orbd/infrastructure/mcpicon"
)

// IconSource loads icons for one connector. A nil Scanner.Icons leaves them empty.
type IconSource interface {
	Load(ctx context.Context, ep mcpicon.Endpoint) []domain.Icon
}

// secretDeleter removes a keychain item. *keychain.Store implements it.
type secretDeleter interface {
	Delete(ctx context.Context, account string) error
}

// Inherit registers the given scan IDs as Orb's own. Stored records keep no
// origin. Skill and rule paths stay so they can still be read.
func (s *Scanner) Inherit(ctx context.Context, ids []string) ([]domain.Borrowable, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	found, err := s.collect(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]foundItem, len(found))
	for _, f := range found {
		byID[f.item.ID] = f
	}
	chosen := make([]foundItem, 0, len(ids))
	out := make([]domain.Borrowable, 0, len(ids))
	for _, id := range ids {
		f, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("borrow: %s is not in the current scan", id)
		}
		f.item.Origin = ""
		if f.mcp != nil {
			rec := *f.mcp
			rec.Origin = ""
			rec.Path = ""
			f.mcp = &rec
		}
		chosen = append(chosen, f)
		out = append(out, f.item)
	}
	if err := s.writeChosen(ctx, chosen); err != nil {
		return nil, err
	}
	return out, nil
}

// Connectors lists MCP servers in Orb's borrowed config. Summaries are redacted.
// When Icons is set, each row includes the icons checked for that server.
func (s *Scanner) Connectors(ctx context.Context) ([]domain.Connector, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	recs, err := s.mcpRecords()
	if err != nil {
		return nil, err
	}
	out := make([]domain.Connector, len(recs))
	var wg sync.WaitGroup
	for i, rec := range recs {
		out[i] = domain.Connector{
			ID:        domain.ConnectorID(rec.ID),
			Name:      rec.Name,
			Transport: rec.Transport,
			Summary:   summarize(rec),
			Enabled:   rec.Enabled,
		}
		if s.Icons == nil {
			continue
		}
		i, rec := i, rec
		wg.Go(func() {
			out[i].Icons = s.Icons.Load(ctx, s.endpoint(ctx, rec))
		})
	}
	wg.Wait()
	// Icon checks can take several seconds. Read the file again so a connector
	// removed or edited in that window is not published from the stale list.
	fresh, err := s.mcpRecords()
	if err != nil {
		return nil, err
	}
	byID := make(map[string]domain.Connector, len(out))
	for _, c := range out {
		byID[string(c.ID)] = c
	}
	final := make([]domain.Connector, 0, len(fresh))
	for _, rec := range fresh {
		c, ok := byID[rec.ID]
		same := ok && c.Name == rec.Name && c.Transport == rec.Transport && c.Enabled == rec.Enabled && c.Summary == summarize(rec)
		if !same {
			c = domain.Connector{
				ID:        domain.ConnectorID(rec.ID),
				Name:      rec.Name,
				Transport: rec.Transport,
				Summary:   summarize(rec),
				Enabled:   rec.Enabled,
			}
			if s.Icons != nil {
				c.Icons = s.Icons.Load(ctx, s.endpoint(ctx, rec))
			}
		}
		final = append(final, c)
	}
	sort.Slice(final, func(i, j int) bool { return final[i].ID < final[j].ID })
	return final, nil
}

func (s *Scanner) mcpRecords() ([]mcpRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir, err := s.dataDir()
	if err != nil {
		return nil, err
	}
	file, err := readBorrowed(filepath.Join(dir, "borrowed.json"))
	if err != nil {
		return nil, err
	}
	return append([]mcpRecord(nil), file.MCP...), nil
}

// endpoint restores keychain secrets into the command and headers used to
// start the server. Icon fetches do not see those values.
func (s *Scanner) endpoint(ctx context.Context, rec mcpRecord) mcpicon.Endpoint {
	return mcpicon.Endpoint{
		ID:        rec.ID,
		Name:      rec.Name,
		Transport: rec.Transport,
		Command:   rec.Command,
		Args:      s.restoreArgs(ctx, rec),
		URL:       rec.URL,
		Env:       s.restoreMap(ctx, rec.Name, rec.Env, envAccount),
		Headers:   s.restoreMap(ctx, rec.Name, rec.Headers, headerAccount),
	}
}

func (s *Scanner) restoreArgs(ctx context.Context, rec mcpRecord) []string {
	out := append([]string(nil), rec.Args...)
	for i, arg := range out {
		if !strings.Contains(arg, "<redacted>") {
			continue
		}
		secret, ok := s.readSecret(ctx, argAccount(rec.Name, i))
		if !ok {
			continue
		}
		out[i] = strings.Replace(arg, "<redacted>", secret, 1)
	}
	return out
}

func (s *Scanner) restoreMap(ctx context.Context, name string, keys []string, account func(name, key string) string) map[string]string {
	if len(keys) == 0 {
		return nil
	}
	out := make(map[string]string, len(keys))
	for _, key := range keys {
		secret, ok := s.readSecret(ctx, account(name, key))
		if !ok {
			continue
		}
		out[key] = secret
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (s *Scanner) readSecret(ctx context.Context, account string) (string, bool) {
	type reader interface {
		Read(context.Context, string, string) (string, error)
	}
	r, ok := s.Keys.(reader)
	if !ok || r == nil {
		return "", false
	}
	v, err := r.Read(ctx, keychain.Service, account)
	if err != nil || v == "" {
		return "", false
	}
	return v, true
}

// RemoveConnector deletes one MCP server and its keychain secrets.
func (s *Scanner) RemoveConnector(ctx context.Context, id domain.ConnectorID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == "" {
		return fmt.Errorf("that connector is gone")
	}
	dir, err := s.dataDir()
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "borrowed.json")
	file, err := readBorrowed(path)
	if err != nil {
		return err
	}
	var rec mcpRecord
	found := false
	next := make([]mcpRecord, 0, len(file.MCP))
	for _, item := range file.MCP {
		if item.ID == string(id) {
			rec = item
			found = true
			continue
		}
		next = append(next, item)
	}
	if !found {
		return fmt.Errorf("that connector is gone")
	}
	if err := deleteSecrets(ctx, s.Keys, rec); err != nil {
		return err
	}
	file.MCP = next
	return writeBorrowed(path, file)
}

func deleteSecrets(ctx context.Context, keys SecretWriter, rec mcpRecord) error {
	var accounts []string
	for _, key := range rec.Env {
		accounts = append(accounts, envAccount(rec.Name, key))
	}
	for _, key := range rec.Headers {
		accounts = append(accounts, headerAccount(rec.Name, key))
	}
	for i, arg := range rec.Args {
		if strings.Contains(arg, "<redacted>") {
			accounts = append(accounts, argAccount(rec.Name, i))
		}
	}
	if len(accounts) == 0 {
		return nil
	}
	deleter, ok := keys.(secretDeleter)
	if !ok || keys == nil {
		return fmt.Errorf("borrow: no keychain is configured")
	}
	for _, account := range accounts {
		if err := deleter.Delete(ctx, account); err != nil {
			return fmt.Errorf("borrow: keychain: %w", err)
		}
	}
	return nil
}
