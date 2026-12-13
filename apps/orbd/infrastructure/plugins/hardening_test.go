package plugins

import (
	"strings"
	"testing"
)

// TestGitAddressNeverAnOption: an address that starts with a dash would
// reach git as an option, so it is not a git address at all.
func TestGitAddressNeverAnOption(t *testing.T) {
	for _, bad := range []string{"--upload-pack=touch.git", "-c core.sshCommand=x.git", "ext::sh -c x.git", "a.git\nb"} {
		if isGitAddress(bad) {
			t.Errorf("%q read as a git address", bad)
		}
	}
	for _, good := range []string{"https://github.com/o/r", "git@github.com:o/r.git", "/tmp/repo.git"} {
		if !isGitAddress(good) {
			t.Errorf("%q not read as a git address", good)
		}
	}
}

// TestPluginEnvKeepsOrbdSecrets: a plugin's program never inherits orbd's
// own variables, which may hold API keys.
func TestPluginEnvKeepsOrbdSecrets(t *testing.T) {
	t.Setenv("DASHSCOPE_API_KEY", "sk-test")
	t.Setenv("PATH", "/usr/bin:/bin")
	env := strings.Join(pluginEnv(), "\n")
	if strings.Contains(env, "DASHSCOPE_API_KEY") {
		t.Fatal("orbd's API key reached the plugin's environment")
	}
	if !strings.Contains(env, "PATH=/usr/bin:/bin") {
		t.Fatal("the plugin lost PATH")
	}
}
