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
	// DeepSeekService is the shared DeepSeek key's service. A one-time
	// migration copies whichever account is stored there into Orb's own
	// brain/deepseek item. The account is not fixed.
	DeepSeekService = "codex-deepseek-api-key"
	// DeepSeekKeyRef is the profile reference older builds used for that
	// shared item. Migration rewrites it to brain/deepseek. Lookup does not
	// read it.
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

// Lookup resolves an account Orb owns. Profile selection never contains the
// credential itself.
func (s *Store) Lookup(ctx context.Context, ref string) (string, error) {
	return s.Read(ctx, Service, ref)
}

// Exists reports whether a generic password is present. The password is not
// read, so macOS does not prompt to reveal it.
func (s *Store) Exists(ctx context.Context, service, account string) (bool, error) {
	if service == "" || account == "" {
		return false, fmt.Errorf("keychain: service and account are required")
	}
	_, _, err := s.exec(ctx, securityBin, "find-generic-password", "-s", service, "-a", account)
	return err == nil, nil
}

// Attributes returns the keychain item's attribute dump. The password flag
// is omitted, so the secret is not returned and macOS does not prompt.
func (s *Store) Attributes(ctx context.Context, service, account string) (string, error) {
	if service == "" || account == "" {
		return "", fmt.Errorf("keychain: service and account are required")
	}
	stdout, stderr, err := s.exec(ctx, securityBin, "find-generic-password", "-s", service, "-a", account)
	if err != nil {
		return "", fmt.Errorf("keychain: read %s: %w", service, scrub(stderr, err, ""))
	}
	return stdout, nil
}

// ReadService returns the password of the first generic item for service.
// No account is passed. The value is never logged from this package.
func (s *Store) ReadService(ctx context.Context, service string) (string, error) {
	if service == "" {
		return "", fmt.Errorf("keychain: service is required")
	}
	stdout, stderr, err := s.exec(ctx, securityBin, "find-generic-password", "-s", service, "-w")
	if err != nil {
		return "", fmt.Errorf("keychain: read %s: %w", service, scrub(stderr, err, ""))
	}
	return strings.TrimRight(stdout, "\r\n"), nil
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

// Delete removes a generic password Orb stored. A missing item is success.
func (s *Store) Delete(ctx context.Context, account string) error {
	if account == "" {
		return fmt.Errorf("keychain: account is required")
	}
	_, stderr, err := s.exec(ctx, securityBin,
		"delete-generic-password", "-s", Service, "-a", account)
	if err != nil {
		if strings.Contains(strings.ToLower(stderr), "could not be found") {
			return nil
		}
		return fmt.Errorf("keychain: delete %s: %w", account, scrub(stderr, err, ""))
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
