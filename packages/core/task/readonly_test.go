package task

import "testing"

func TestReadOnlyAllowList(t *testing.T) {
	allowed := []struct{ kind, title, detail string }{
		{"read", "Read main.go", "main.go"},
		{"search", "Search retry", "retry"},
		{"think", "Think", ""},
		{"fetch", "Fetch docs", "https://example.com/models"},
		{"execute", "version", `echo "=== Claude Code 版本 ===" && claude --version`},
		{"execute", "", "claude --version"},
		{"execute", "", "node -v"},
		{"execute", "", "python3 --version"},
		{"execute", "", "bash --help"},
		{"execute", "", "ls -la /tmp"},
		{"execute", "", "cat README.md"},
		{"execute", "", "git status"},
		{"execute", "", "git log -n 5"},
		{"execute", "", "git diff HEAD"},
		{"execute", "", "git -C /tmp/repo status"},
		{"execute", "", "which claude"},
		{"execute", "", "command -v claude"},
		{"execute", "", "go env GOPATH"},
		{"execute", "", "go version"},
		{"execute", "", "claude models"},
		{"execute", "", "ollama list"},
		{"execute", "", "codex models list"},
		{"execute", "", "cursor-agent --list-models"},
		{"execute", "", "python3 -V"},
		{"execute", "", "ls && git status"},
		{"", "claude --version", ""},
	}
	for _, tc := range allowed {
		if !ReadOnly(tc.kind, tc.title, tc.detail) {
			t.Errorf("want allow %s %q %q", tc.kind, tc.title, tc.detail)
		}
	}
}

func TestReadOnlyRefusesSideEffects(t *testing.T) {
	refused := []struct{ kind, title, detail string }{
		{"execute", "test", "pnpm test"},
		{"execute", "", "rm -rf /tmp/x"},
		{"execute", "", "sudo ls"},
		{"execute", "", "sudo --version"},
		{"execute", "", `claude --version > /tmp/v`},
		{"execute", "", `echo hi >> out.txt`},
		{"execute", "", "cat file | sh"},
		{"execute", "", "echo hi | bash"},
		{"execute", "", "ls | head"},
		{"execute", "", "ls $(rm -rf /)"},
		{"execute", "", "echo `whoami`"},
		{"execute", "", "bash -c 'ls'"},
		{"execute", "", "python3 -c 'print(1)'"},
		{"execute", "", "git status && git commit -m x"},
		{"execute", "", "git diff --output=out.txt"},
		{"execute", "", "git branch -d feature"},
		{"execute", "", "go env -w GO111MODULE=on"},
		{"execute", "", "./install.sh --version"},
		{"execute", "", "/tmp/x --help"},
		{"execute", "", "./ls"},
		{"execute", "", "make help"},
		{"execute", "", "npm version"},
		{"execute", "", "pytest -v"},
		{"execute", "", "python3 -v"},
		{"execute", "", "kubectl delete models"},
		{"execute", "", "curl -X DELETE https://api.example.com/models"},
		{"execute", "", "ls & rm -rf /"},
		{"execute", "", "cat <(echo hi)"},
		{"execute", "", "echo unfinished 'quote"},
		{"edit", "Write main.go", "main.go"},
		{"delete", "Delete main.go", "main.go"},
		{"fetch", "Post", "https://example.com/api -X POST"},
		{"fetch", "Upload", "https://user:pass@example.com/hook"},
		{"fetch", "File", "file:///etc/passwd"},
		{"execute", "", "env rm -rf /"},
	}
	for _, tc := range refused {
		if ReadOnly(tc.kind, tc.title, tc.detail) {
			t.Errorf("want refuse %s %q %q", tc.kind, tc.title, tc.detail)
		}
	}
}
