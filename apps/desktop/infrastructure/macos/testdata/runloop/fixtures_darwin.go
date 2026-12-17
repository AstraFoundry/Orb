package runloop

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func Fixtures(t *testing.T, ctx context.Context, source string) func(string, ...string) (int, <-chan string) {
	t.Helper()
	root := t.TempDir()
	bin := filepath.Join(root, "fixture")
	if out, err := exec.CommandContext(ctx, "clang", "-fobjc-arc", "-framework", "Cocoa", source, "-o", bin).CombinedOutput(); err != nil {
		t.Fatalf("compile fixture: %v %s", err, out)
	}
	return func(name string, args ...string) (int, <-chan string) {
		dir := filepath.Join(root, name+".app", "Contents")
		path := filepath.Join(dir, "MacOS", name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		info := fmt.Sprintf(`<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>si.astrafoundry.fixture.%s</string><key>CFBundleExecutable</key><string>%s</string><key>CFBundlePackageType</key><string>APPL</string></dict></plist>`, name, name)
		if err := os.WriteFile(filepath.Join(dir, "Info.plist"), []byte(info), 0600); err != nil {
			t.Fatal(err)
		}
		if len(args) > 0 && args[0] == "labels" {
			localized := filepath.Join(dir, "Resources", "zh-Hans.lproj")
			if err := os.MkdirAll(localized, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(localized, "InfoPlist.strings"), []byte(`"CFBundleDisplayName" = "示例画板";`), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Link(bin, path); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, path, args...)
		cmd.Stderr = os.Stderr
		pipe, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err = cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		events := make(chan string, 2)
		go func() {
			scanner := bufio.NewScanner(pipe)
			defer close(events)
			for scanner.Scan() {
				events <- scanner.Text()
			}
		}()
		return cmd.Process.Pid, events
	}
}
