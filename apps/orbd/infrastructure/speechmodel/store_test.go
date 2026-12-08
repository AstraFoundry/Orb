package speechmodel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"orb.local/core/domain"
)

func TestCatalogMatchesArionEntry(t *testing.T) {
	art := Catalog()
	if art.ID != "qwen3-asr-1.7b-gguf-q8" || art.File != "Qwen3-ASR-1.7B-Q8_0.gguf" {
		t.Fatalf("%+v", art)
	}
	if art.SHA256 != "5f219b78a1d9c3b9e97da27708b36f8a0bc1bfc1650b541c0a6dbaf87c9a62d0" || art.Size != 2176109216 {
		t.Fatalf("digest or size: %+v", art)
	}
	if art.Runtime != "speech.cpp" || art.Version != "0.8.11" || art.Rate != 16000 || art.Channels != 1 {
		t.Fatalf("runtime or audio: %+v", art)
	}
	if got := art.Mirrors["huggingface.co"]; len(got) != 1 || got[0] != "hf-mirror.com" {
		t.Fatalf("mirrors: %v", art.Mirrors)
	}
}

func TestReuseAcceptedAndRejected(t *testing.T) {
	body := []byte("qwen-weights")
	art := artifactFor(body, "")
	dir := t.TempDir()
	arion := filepath.Join(dir, "arion")
	writeVerified(t, arion, art, body)
	var hashes atomic.Int32
	s := &Store{
		DataDir: dir, ArionDir: arion, Artifact: art,
		hashFile: func(path string) (string, error) {
			hashes.Add(1)
			return hashFile(path)
		},
	}
	got := s.Detect(context.Background())
	if got.State != domain.SpeechModelReady || got.From != "arion" || s.File() != filepath.Join(arion, art.File) {
		t.Fatalf("reuse: %+v file %s", got, s.File())
	}
	if hashes.Load() != 1 {
		t.Fatalf("hashed %d times", hashes.Load())
	}
	again := s.Detect(context.Background())
	if again.State != domain.SpeechModelReady || hashes.Load() != 1 {
		t.Fatalf("rehashed: %+v hashes %d", again, hashes.Load())
	}
	path := filepath.Join(arion, art.File)
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(path, future, future); err != nil {
		t.Fatal(err)
	}
	if got := s.Detect(context.Background()); got.State != domain.SpeechModelReady || hashes.Load() != 2 {
		t.Fatalf("mtime change hashes=%d state=%s", hashes.Load(), got.State)
	}
}

func TestReuseRejectsDigestOrSize(t *testing.T) {
	body := []byte("qwen-weights")
	art := artifactFor(body, "")
	dir := t.TempDir()
	var hashes atomic.Int32
	hash := func(path string) (string, error) {
		hashes.Add(1)
		return hashFile(path)
	}

	badDigest := filepath.Join(dir, "digest")
	writeVerified(t, badDigest, art, body)
	markerPath := filepath.Join(badDigest, ".verified.json")
	if err := os.WriteFile(markerPath, []byte(`{"artifact":"qwen3-asr-1.7b-gguf-q8","files":{"model.gguf":"0000000000000000000000000000000000000000000000000000000000000000"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Store{DataDir: dir, ArionDir: badDigest, Artifact: art, hashFile: hash}
	if got := s.Detect(context.Background()); got.State != domain.SpeechModelMissing || hashes.Load() != 0 {
		t.Fatalf("digest mismatch accepted: %+v hashes %d", got, hashes.Load())
	}

	badSize := filepath.Join(dir, "size")
	writeVerified(t, badSize, art, body[:len(body)-1])
	// Marker claims the full digest and the catalog size, but the file is short.
	writeMarker(t, badSize, art, art.SHA256)
	s = &Store{DataDir: dir, ArionDir: badSize, Artifact: art, hashFile: hash}
	if got := s.Detect(context.Background()); got.State != domain.SpeechModelMissing || hashes.Load() != 0 {
		t.Fatalf("size mismatch accepted: %+v hashes %d", got, hashes.Load())
	}
}

func TestOwnStoreUsedWhenArionIsAbsent(t *testing.T) {
	body := []byte("orb-weights")
	art := artifactFor(body, "")
	dir := t.TempDir()
	own := filepath.Join(dir, "models", art.ID)
	writeVerified(t, own, art, body)
	s := &Store{DataDir: dir, ArionDir: filepath.Join(dir, "no-arion"), Artifact: art}
	got := s.Detect(context.Background())
	if got.State != domain.SpeechModelReady || got.From != "orb" {
		t.Fatalf("%+v", got)
	}
	if s.File() != filepath.Join(own, art.File) {
		t.Fatal(s.File())
	}
}

func TestArionWinsOverOwnStore(t *testing.T) {
	body := []byte("shared-weights")
	art := artifactFor(body, "")
	dir := t.TempDir()
	arion := filepath.Join(dir, "arion")
	writeVerified(t, arion, art, body)
	writeVerified(t, filepath.Join(dir, "models", art.ID), art, body)
	s := &Store{DataDir: dir, ArionDir: arion, Artifact: art}
	got := s.Detect(context.Background())
	if got.From != "arion" || s.File() != filepath.Join(arion, art.File) {
		t.Fatalf("%+v %s", got, s.File())
	}
}

func TestDownloadChecksumResumeMirrorAndOffline(t *testing.T) {
	body := bytesRepeat(4000)
	good := sha256.Sum256(body)

	t.Run("download", func(t *testing.T) {
		dir := t.TempDir()
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			_, _ = w.Write(body)
		}))
		defer srv.Close()
		var mu sync.Mutex
		var got []domain.SpeechModel
		fixed := time.Unix(1_700_000_000, 0)
		s := testStore(dir, artifactFor(body, srv.URL+"/model.gguf"))
		s.Client = srv.Client()
		s.readSize = 64
		s.now = func() time.Time { return fixed }
		s.Publish = func(m domain.SpeechModel) {
			mu.Lock()
			got = append(got, m)
			mu.Unlock()
		}
		if err := s.run(context.Background()); err != nil {
			t.Fatal(err)
		}
		if s.Detect(context.Background()).From != "orb" {
			t.Fatal(s.Detect(context.Background()))
		}
		onDisk, err := os.ReadFile(s.File())
		if err != nil || string(onDisk) != string(body) {
			t.Fatalf("published %v %d", err, len(onDisk))
		}
		downloading := 0
		for _, m := range snapshot(&mu, got) {
			if m.State == domain.SpeechModelDownloading {
				downloading++
			}
		}
		if downloading > 2 {
			t.Fatalf("progress published %d downloading updates, want at most 2", downloading)
		}
		if hex.EncodeToString(good[:]) != s.art().SHA256 {
			t.Fatal("fixture hash")
		}
	})

	t.Run("checksum", func(t *testing.T) {
		dir := t.TempDir()
		bad := bytesRepeat(len(body))
		bad[0] ^= 0xff
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(bad)
		}))
		defer srv.Close()
		art := artifactFor(body, srv.URL+"/model.gguf")
		s := testStore(dir, art)
		s.Client = srv.Client()
		if err := s.run(context.Background()); err == nil || s.current.Problem != problemChecksum {
			t.Fatalf("err %v problem %q", err, s.current.Problem)
		}
	})

	t.Run("resume", func(t *testing.T) {
		dir := t.TempDir()
		var ranged atomic.Bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Range") == "" {
				t.Errorf("missing range")
				http.Error(w, "range", http.StatusBadRequest)
				return
			}
			ranged.Store(true)
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(body[10:])
		}))
		defer srv.Close()
		art := artifactFor(body, srv.URL+"/model.gguf")
		partial := filepath.Join(dir, "models", ".downloads", art.SHA256+".partial")
		if err := os.MkdirAll(filepath.Dir(partial), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(partial, body[:10], 0o600); err != nil {
			t.Fatal(err)
		}
		s := testStore(dir, art)
		s.Client = srv.Client()
		if err := s.run(context.Background()); err != nil {
			t.Fatal(err)
		}
		if !ranged.Load() || s.File() == "" {
			t.Fatal("resume did not publish")
		}
	})

	t.Run("mirror", func(t *testing.T) {
		dir := t.TempDir()
		mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(body)
		}))
		defer mirror.Close()
		primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "down", http.StatusBadGateway)
		}))
		defer primary.Close()
		art := artifactFor(body, primary.URL+"/model.gguf")
		s := testStore(dir, art)
		s.Client = http.DefaultClient
		s.Mirrors = map[string][]string{mustHost(t, primary.URL): {mustHost(t, mirror.URL)}}
		if err := s.run(context.Background()); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("offline", func(t *testing.T) {
		dir := t.TempDir()
		srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		url := srv.URL
		srv.Close()
		s := testStore(dir, artifactFor(body, url+"/model.gguf"))
		if err := s.run(context.Background()); err == nil || s.current.Problem != problemOffline {
			t.Fatalf("err %v problem %q", err, s.current.Problem)
		}
	})

	t.Run("disk", func(t *testing.T) {
		dir := t.TempDir()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(body)
		}))
		defer srv.Close()
		s := testStore(dir, artifactFor(body, srv.URL+"/model.gguf"))
		s.Client = srv.Client()
		s.writeErr = syscall.ENOSPC
		if err := s.run(context.Background()); err == nil || s.current.Problem != problemDisk {
			t.Fatalf("err %v problem %q", err, s.current.Problem)
		}
	})
}

func TestInstallDoesNotDownloadTwice(t *testing.T) {
	body := []byte("once")
	started := make(chan struct{})
	release := make(chan struct{})
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		select {
		case <-started:
		default:
			close(started)
		}
		<-release
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	s := testStore(t.TempDir(), artifactFor(body, srv.URL+"/model.gguf"))
	s.Client = srv.Client()
	done := make(chan struct{})
	s.Publish = func(m domain.SpeechModel) {
		if m.State == domain.SpeechModelReady || m.State == domain.SpeechModelFailed {
			select {
			case <-done:
			default:
				close(done)
			}
		}
	}
	s.Install()
	s.Install()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("download did not start")
	}
	if hits.Load() != 1 {
		t.Fatalf("downloads started: %d", hits.Load())
	}
	close(release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("install did not finish")
	}
}

func TestDetectDoesNotDownload(t *testing.T) {
	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit = true }))
	defer srv.Close()
	s := testStore(t.TempDir(), artifactFor([]byte("x"), srv.URL+"/model.gguf"))
	s.Client = srv.Client()
	if got := s.Detect(context.Background()); got.State != domain.SpeechModelMissing || hit {
		t.Fatalf("%+v hit %v", got, hit)
	}
	if got := s.Detect(context.Background()); got.SizeBytes != 1 || got.Name == "" {
		t.Fatalf("%+v", got)
	}
}

func testStore(dir string, art Artifact) *Store {
	return &Store{DataDir: dir, ArionDir: filepath.Join(dir, "no-arion"), Artifact: art}
}

func artifactFor(body []byte, rawURL string) Artifact {
	sum := sha256.Sum256(body)
	return Artifact{
		ID: "qwen3-asr-1.7b-gguf-q8", Name: "Qwen3-ASR 1.7B", File: "model.gguf",
		URL: rawURL, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(body)),
		Rate: 16000, Channels: 1,
	}
}

func writeVerified(t *testing.T, dir string, art Artifact, body []byte) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, art.File), body, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	writeMarker(t, dir, art, hex.EncodeToString(sum[:]))
}

func writeMarker(t *testing.T, dir string, art Artifact, sum string) {
	t.Helper()
	body, err := json.Marshal(marker{Artifact: art.ID, Files: map[string]string{art.File: sum}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".verified.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}
}

func bytesRepeat(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i)
	}
	return b
}

func snapshot(mu *sync.Mutex, in []domain.SpeechModel) []domain.SpeechModel {
	mu.Lock()
	defer mu.Unlock()
	return append([]domain.SpeechModel(nil), in...)
}

func mustHost(t *testing.T, raw string) string {
	t.Helper()
	u, err := http.NewRequest(http.MethodGet, raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	return u.URL.Host
}
