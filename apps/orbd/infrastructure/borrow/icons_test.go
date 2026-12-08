package borrow

import (
	"context"
	"path/filepath"
	"testing"

	"orb.local/core/domain"
	"orb.local/orbd/infrastructure/keychain"
	"orb.local/orbd/infrastructure/mcpicon"
)

func TestConnectorsAttachIconsAndRestoreSecrets(t *testing.T) {
	dir := t.TempDir()
	keys := memSecrets{m: map[string]string{
		"mcp/demo/arg/1":                "s3cr3t",
		"mcp/demo/TOKEN":                "env-secret",
		"mcp/demo/header/Authorization": "Bearer secret",
	}}
	var got mcpicon.Endpoint
	s := &Scanner{
		DataDir: dir,
		Keys:    keys,
		Icons: iconFn(func(ep mcpicon.Endpoint) []domain.Icon {
			got = ep
			return []domain.Icon{{
				Src: "data:image/png;base64,aaaa", MimeType: "image/png",
				Sizes: []string{"16x16"}, Theme: "dark",
			}}
		}),
	}
	if err := writeBorrowed(filepath.Join(dir, "borrowed.json"), borrowedFile{MCP: []mcpRecord{{
		ID: "mcp:local:demo", Name: "demo", Transport: "stdio", Command: "demo",
		Args: []string{"--token", "<redacted>"}, Env: []string{"TOKEN"},
		Headers: []string{"Authorization"}, Enabled: true,
	}}}); err != nil {
		t.Fatal(err)
	}
	list, err := s.Connectors(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || len(list[0].Icons) != 1 || list[0].Icons[0].Theme != "dark" || list[0].Icons[0].Sizes[0] != "16x16" {
		t.Fatalf("connectors = %+v", list)
	}
	if len(got.Args) != 2 || got.Args[1] != "s3cr3t" || got.Env["TOKEN"] != "env-secret" || got.Headers["Authorization"] != "Bearer secret" {
		t.Fatal("secrets were not restored onto the endpoint")
	}
	if got.Command != "demo" || got.Transport != "stdio" {
		t.Fatalf("endpoint = %+v", got)
	}
}

type memSecrets struct{ m map[string]string }

func (memSecrets) Write(context.Context, string, string) error { return nil }

func (m memSecrets) Read(_ context.Context, service, account string) (string, error) {
	if service != keychain.Service {
		return "", errSecret
	}
	v, ok := m.m[account]
	if !ok {
		return "", errSecret
	}
	return v, nil
}

type errString string

func (e errString) Error() string { return string(e) }

const errSecret errString = "missing"

type iconFn func(mcpicon.Endpoint) []domain.Icon

func (f iconFn) Load(_ context.Context, ep mcpicon.Endpoint) []domain.Icon { return f(ep) }
