// Package keychain reads and writes generic passwords through the macOS
// security tool. It never logs secret values.
package keychain

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

const (
	// Service is the keychain service for secrets Orb owns.
	Service = "si.astrafoundry.orb"
	// DeepSeekService and DeepSeekAccount locate the shared DeepSeek API key.
	// Orb reads that item and does not write it.
	DeepSeekService = "codex-deepseek-api-key"
	DeepSeekAccount = "steven"
	// DeepSeekKeyRef selects the existing shared item in a model profile.
	DeepSeekKeyRef = "brain/deepseek-shared"
	// OpenAIAccount is Orb's generic OpenAI-compatible API key.
	OpenAIAccount = "brain/openai-compatible"
	// OpenAIBaseAccount is the base URL for that provider, when it is stored
	// beside the key instead of in settings.
	OpenAIBaseAccount = "brain/openai-compatible/base-url"

	securityBin = "/usr/bin/security"
)

// Runner executes a command and returns its stdout and stderr.
// stdout may contain a secret; callers must not log it.
type Runner func(ctx context.Context, name string, args ...string) (stdout, stderr string, err error)

// Store talks to the login keychain.
type Store struct {
	// Run overrides the security binary. Tests set it. Nil uses /usr/bin/security.
	Run Runner
}

// Lookup resolves an Orb account or the reserved reference to the shared
// DeepSeek item. Profile selection never contains the credential itself.
func (s *Store) Lookup(ctx context.Context, ref string) (string, error) {
	if ref == DeepSeekKeyRef {
		return s.Read(ctx, DeepSeekService, DeepSeekAccount)
	}
	return s.Read(ctx, Service, ref)
}

// Read returns the generic password for service and account.
// The value is never written to a log from this package.
func (s *Store) Read(ctx context.Context, service, account string) (string, error) {
	if service == "" || account == "" {
		return "", fmt.Errorf("keychain: service and account are required")
	}
	stdout, stderr, err := s.exec(ctx, securityBin,
		"find-generic-password", "-s", service, "-a", account, "-w")
	if err != nil {
		return "", fmt.Errorf("keychain: read %s: %w", service, scrub(stderr, err, ""))
	}
	return strings.TrimRight(stdout, "\r\n"), nil
}

// Write stores secret under Orb's own service (add-generic-password -U).
// It refuses to write any other service. The secret is never logged.
func (s *Store) Write(ctx context.Context, account, secret string) error {
	if account == "" {
		return fmt.Errorf("keychain: account is required")
	}
	if secret == "" {
		return fmt.Errorf("keychain: secret is empty")
	}
	if strings.ContainsAny(account, "\r\n") || strings.ContainsAny(secret, "\r\n") {
		return fmt.Errorf("keychain: account or secret contains a newline")
	}
	_, stderr, err := s.exec(ctx, securityBin,
		"add-generic-password", "-U", "-s", Service, "-a", account, "-w", secret)
	if err != nil {
		return fmt.Errorf("keychain: write %s: %w", account, scrub(stderr, err, secret))
	}
	return nil
}

func (s *Store) exec(ctx context.Context, name string, args ...string) (string, string, error) {
	run := s.Run
	if run == nil {
		run = realRun
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return run(ctx, name, args...)
}

func realRun(ctx context.Context, name string, args ...string) (string, string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

// scrub builds an error that may include a short stderr excerpt and never
// includes secret.
func scrub(stderr string, err error, secret string) error {
	msg := strings.TrimSpace(stderr)
	if secret != "" {
		msg = strings.ReplaceAll(msg, secret, "<redacted>")
	}
	if len(msg) > 200 {
		msg = msg[:200]
	}
	if msg == "" {
		return err
	}
	return fmt.Errorf("%s: %w", msg, err)
}
