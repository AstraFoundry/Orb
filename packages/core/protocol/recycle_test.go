package protocol

import (
	"os"
	"path/filepath"
	"testing"
)

func bundled() Build {
	return Build{Version: "0.1.0", Path: "/Applications/Orb.app/Contents/Resources/orbd", Dev: 1, Ino: 10, Size: 100, Mtime: 20}
}

func TestRecycleLeavesDevelopmentDaemons(t *testing.T) {
	running := bundled()
	running.Ino = 99
	if got := DecideRecycle(false, running, bundled(), true); got != RecycleCurrent {
		t.Fatalf("unpackaged recycle = %v", got)
	}
}

func TestRecycleKeepsTheSamePackagedBinary(t *testing.T) {
	if got := DecideRecycle(true, bundled(), bundled(), true); got != RecycleCurrent {
		t.Fatalf("same binary recycle = %v", got)
	}
}

func TestRecycleReplacesADifferentPackagedBinary(t *testing.T) {
	cases := []struct {
		name string
		edit func(*Build)
	}{
		{"path", func(b *Build) { b.Path = "/Applications/Orb.app/Contents/MacOS/orbd" }},
		{"device", func(b *Build) { b.Dev = 2 }},
		{"inode", func(b *Build) { b.Ino = 11 }},
		{"size", func(b *Build) { b.Size = 101 }},
		{"mtime", func(b *Build) { b.Mtime = 21 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			running := bundled()
			tc.edit(&running)
			if got := DecideRecycle(true, running, bundled(), true); got != RecycleStale {
				t.Fatalf("recycle = %v", got)
			}
		})
	}
}

func TestRecycleTreatsALegacyRecordAsStale(t *testing.T) {
	if got := DecideRecycle(true, Build{}, bundled(), true); got != RecycleStale {
		t.Fatalf("legacy recycle = %v", got)
	}
}

func TestRecycleKeepsAPartialStamp(t *testing.T) {
	running := bundled()
	running.Ino = 0
	if got := DecideRecycle(true, running, bundled(), true); got != RecycleUnverified {
		t.Fatalf("partial recycle = %v", got)
	}
}

func TestRecycleKeepsAnUnstatedBundle(t *testing.T) {
	if got := DecideRecycle(true, bundled(), Build{}, false); got != RecycleUnverified {
		t.Fatalf("unknown bundle recycle = %v", got)
	}
	incomplete := bundled()
	incomplete.Size = 0
	if got := DecideRecycle(true, bundled(), incomplete, true); got != RecycleUnverified {
		t.Fatalf("incomplete bundle recycle = %v", got)
	}
}

func TestRecycleReplacesWhenReleaseVersionsDiffer(t *testing.T) {
	running := bundled()
	next := bundled()
	next.Version = "0.2.0"
	if got := DecideRecycle(true, running, next, true); got != RecycleStale {
		t.Fatalf("version recycle = %v", got)
	}
}

func TestRecycleIgnoresDevVersionWhenTheFileMatches(t *testing.T) {
	running := bundled()
	running.Version = "dev"
	next := bundled()
	next.Version = ""
	if got := DecideRecycle(true, running, next, true); got != RecycleCurrent {
		t.Fatalf("dev version recycle = %v", got)
	}
}

func TestReadBuildRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "orbd")
	if err := os.WriteFile(path, []byte("orbd-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "linked")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	got, err := ReadBuild(link, "0.1.0")
	if err != nil {
		t.Fatal(err)
	}
	again, err := ReadBuild(path, "0.1.0")
	if err != nil {
		t.Fatal(err)
	}
	if got != again {
		t.Fatalf("symlink stat %+v, file stat %+v", got, again)
	}
	if !got.complete() || got.Version != "0.1.0" || got.Size != int64(len("orbd-binary")) {
		t.Fatalf("build %+v", got)
	}
	if Packaged(got.Path) {
		t.Fatalf("temp path looked packaged: %s", got.Path)
	}
	if !Packaged("/Applications/Orb.app/Contents/Resources/orbd") {
		t.Fatal("app bundle path")
	}
}
