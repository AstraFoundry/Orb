//go:build orbqta

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"orb.local/core/agent"
	"orb.local/core/gateway"
	"orb.local/core/goal"
	"orb.local/core/task"
	"orb.local/orbd/infrastructure/gateway/acp"
)

// As in TestLiveCursor, verify a real ACP session and its outcome. Send
// only synthetic arithmetic in a disposable home with no project context.
func probe(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	key, err := credential(ctx)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "orbtrial-")
	if err != nil {
		return fmt.Errorf("create temporary home: %w", err)
	}
	defer os.RemoveAll(dir)
	env, model, err := clientEnv(dir, id, key)
	if err != nil {
		return err
	}
	// Child startup errors can contain provider details. Emit only stages.
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	for _, command := range acp.Commands() {
		if command.ID != id {
			continue
		}
		a, err := acp.New(acp.Config{Command: command, DefaultCwd: dir, Home: dir, SessionLockDir: dir, Env: env})
		if err != nil {
			return errors.New("adapter initialization failed")
		}
		defer a.Close()
		d := a.Health(ctx)
		fmt.Printf("%s health=%s advertised=%t\n", id, d.Availability, slices.Contains(d.Capabilities.Models, model))
		if d.Availability != gateway.Ready {
			return errors.New("client unavailable")
		}
		if !slices.Contains(d.Capabilities.Models, model) {
			if id == "opencode" {
				return errors.New("requested model not advertised")
			}
			// Some clients expose only their configured default via ACP.
			// A successful answer in that mode cannot attest the model.
			model = ""
		}
		out, err := a.Submit(ctx, gateway.Work{Owner: "trial", BranchID: "math", NewSessionID: "isolated", Instruction: "Do not use tools. Compute 31 times 17. Reply with only the integer.", Cwd: dir, ReadOnly: true, Model: model})
		if err != nil {
			return errors.New("submit failed")
		}
		if out.SessionID != "isolated" || out.StopReason != "end_turn" || strings.TrimSpace(out.Text) != "527" {
			return fmt.Errorf("unexpected outcome (session match=%t, end turn=%t, contains answer=%t, empty=%t)", out.SessionID == "isolated", out.StopReason == "end_turn", strings.Contains(out.Text, "527"), out.Text == "")
		}
		if model == "" {
			return errors.New("arithmetic passed but model identity unverified")
		}
		fmt.Printf("%s model=%s result=pass\n", id, model)
		return nil
	}
	return errors.New("unknown client")
}

func clientEnv(dir, id, key string) ([]string, string, error) {
	env := []string{"HOME=" + dir, "TMPDIR=" + dir, "LANG=en_US.UTF-8", "NO_COLOR=1"}
	for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy", "SSL_CERT_FILE", "NODE_EXTRA_CA_CERTS"} {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	model := "deepseek-flash"
	switch id {
	case "opencode":
		model = "deepseek/deepseek-flash"
		env = append(env, "DEEPSEEK_API_KEY="+key, "OPENCODE_DISABLE_AUTOUPDATE=true", "OPENCODE_DISABLE_MODELS_FETCH=true",
			`OPENCODE_CONFIG_CONTENT={"enabled_providers":["deepseek"],"model":"deepseek/deepseek-flash","small_model":"deepseek/deepseek-flash","permission":"deny","provider":{"deepseek":{"options":{"baseURL":"https://api.deepseek.com/v1"},"models":{"deepseek-flash":{"name":"DeepSeek Flash"}}}}}`)
	case "kimi":
		home := filepath.Join(dir, ".kimi")
		if err := config(home, `default_model = "deepseek-flash"
[providers.deepseek]
type = "openai_legacy"
base_url = "https://api.deepseek.com/v1"
api_key = ""
[models.deepseek-flash]
provider = "deepseek"
model = "deepseek-flash"
max_context_size = 128000
`); err != nil {
			return nil, "", err
		}
		env = append(env, "KIMI_SHARE_DIR="+home, "OPENAI_API_KEY="+key, "OPENAI_BASE_URL=https://api.deepseek.com/v1")
	case "codex":
		home := filepath.Join(dir, ".codex")
		// DeepSeek's documented Responses endpoint, with an environment
		// reference instead of a bearer credential in the TOML.
		if err := config(home, `model = "deepseek-flash"
model_provider = "deepseek"
sandbox_mode = "read-only"
approval_policy = "never"
[model_providers.deepseek]
name = "DeepSeek"
base_url = "https://api.deepseek.com"
wire_api = "responses"
env_key = "DEEPSEEK_API_KEY"
`); err != nil {
			return nil, "", err
		}
		env = append(env, "CODEX_HOME="+home, "DEEPSEEK_API_KEY="+key)
	case "qwen":
		env = append(env, "OPENAI_API_KEY="+key, "OPENAI_BASE_URL=https://api.deepseek.com/v1", "OPENAI_MODEL="+model, "QWEN_CODE_AUTH_TYPE=openai", "QWEN_CODE_DISABLE_AUTO_UPDATE=1")
	case "claude":
		env = append(env, "ANTHROPIC_AUTH_TOKEN="+key, "ANTHROPIC_BASE_URL=https://api.deepseek.com/anthropic", "ANTHROPIC_MODEL="+model, "ANTHROPIC_DEFAULT_SONNET_MODEL="+model, "ANTHROPIC_DEFAULT_OPUS_MODEL="+model, "ANTHROPIC_DEFAULT_HAIKU_MODEL="+model, "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1")
	default:
		return nil, "", errors.New("no DeepSeek route for this client")
	}

	return env, model, nil
}

// Match dispatchbench's in-memory goal setup, replacing its fake ports
// with a single model-checked, tool-denied OpenCode mount.
type worker struct {
	manager      *task.Runtime
	dir          string
	registry     *gateway.Registry
	calls, ended atomic.Int32
}

func (w *worker) close() {
	if w.manager != nil {
		w.manager.Close()
	}
	if w.registry != nil {
		w.registry.Close()
	}
	os.RemoveAll(w.dir)
}
func (t *trial) mount() error {
	dir, err := os.MkdirTemp("", "orbtrial-worker-")
	if err != nil {
		return fmt.Errorf("create worker home: %w", err)
	}
	w := &worker{dir: dir}
	t.work = w
	env, model, err := clientEnv(dir, "opencode", t.ear.key)
	if err != nil {
		return err
	}
	var cmd acp.Command
	for _, c := range acp.Commands() {
		if c.ID == "opencode" {
			cmd = c
		}
	}
	a, err := acp.New(acp.Config{Command: cmd, DefaultCwd: dir, Home: dir, SessionLockDir: dir, Env: env})
	if err != nil {
		return errors.New("cannot initialize OpenCode")
	}
	desc := a.Health(context.Background())
	if desc.Availability != gateway.Ready || len(desc.Capabilities.Models) == 0 || desc.Capabilities.Models[0] != model {
		a.Close()
		return errors.New("OpenCode default DeepSeek model unconfirmed")
	}
	w.registry, err = gateway.NewRegistry(&countedPort{Port: a, w: w})
	if err != nil {
		a.Close()
		return errors.New("cannot mount worker")
	}
	main, err := agent.New(agent.Config{Gateway: w.registry, Goals: goal.NewMemory(), Model: t.model})
	if err != nil {
		return errors.New("cannot initialize Main Agent")
	}
	w.manager, err = task.NewManager(context.Background(), task.Config{Gateway: w.registry, Worker: main.Run, PermissionCeiling: task.GrantReject})
	if err != nil {
		return errors.New("cannot initialize manager")
	}
	return nil
}

// Count real submissions even when the Main Agent handles a task itself.
type countedPort struct {
	gateway.Port
	w *worker
}

func (c *countedPort) Submit(ctx context.Context, work gateway.Work) (gateway.Outcome, error) {
	c.w.calls.Add(1)
	out, err := c.Port.Submit(ctx, work)
	if err != nil {
		return out, fmt.Errorf("worker submit: %w", err)
	}
	if out.StopReason == "end_turn" {
		c.w.ended.Add(1)
	}
	return out, nil
}

func config(home, body string) error {
	if err := os.Mkdir(home, 0700); err != nil {
		return fmt.Errorf("initialize client home: %w", err)
	}
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(body), 0600); err != nil {
		return fmt.Errorf("configure client: %w", err)
	}
	return nil
}
