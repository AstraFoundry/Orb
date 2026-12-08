// Package speechmodel installs Qwen3-ASR 1.7B the way Arion provisions a
// verified model: reuse Arion's copy when its marker matches Orb's catalog,
// otherwise download Orb's own copy. Startup only looks. Download starts
// when Install is called.
package speechmodel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
)

const (
	problemOffline  = "Orb is offline, so the speech model could not be downloaded."
	problemDisk     = "There is not enough disk space for the speech model."
	problemChecksum = "The downloaded speech model did not match its checksum."
	problemSave     = "The speech model could not be saved."

	progressEvery = 250 * time.Millisecond
)

// Store is Orb's speech-model installer. It implements application.SpeechModels.
type Store struct {
	// DataDir is Orb's data directory. The model lives in <DataDir>/models/<id>.
	DataDir string
	// ArionDir overrides Arion's model directory. Empty uses the standard path.
	ArionDir string
	// Artifact overrides the embedded catalog. The zero value uses Catalog().
	Artifact Artifact
	// Publish receives progress. Nil discards it. Install calls it, throttled.
	Publish func(domain.SpeechModel)
	// Client is the downloader. Nil uses a client with a short dial timeout.
	Client *http.Client
	// Mirrors overrides the catalog mirror map.
	Mirrors map[string][]string
	// Language is the user's language for Problem text. Nil stays English.
	Language func() application.Language

	// now is the clock for progress throttling. Tests set it.
	now func() time.Time
	// readSize is the download buffer. Tests shrink it.
	readSize int
	// writeErr, when set, fails the next file write. Tests use it for a full disk.
	writeErr error
	// hashFile hashes a model file. Tests count calls.
	hashFile func(string) (string, error)

	mu           sync.Mutex
	verify       sync.Mutex
	busy         bool
	current      domain.SpeechModel
	have         bool
	file         string
	lastProgress time.Time
}

// Open returns an installer rooted at Orb's data directory for the default
// Qwen3-ASR 1.7B model.
func Open(dataDir string) *Store {
	return &Store{DataDir: dataDir}
}

// OpenArtifact returns an installer for a specific pinned catalog artifact.
func OpenArtifact(dataDir string, art Artifact) *Store {
	return &Store{DataDir: dataDir, Artifact: art}
}

// Install implements application.SpeechModels. It returns immediately.
// A second call while a download is running does nothing.
func (s *Store) Install() {
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		return
	}
	s.busy = true
	s.mu.Unlock()
	go func() {
		_ = s.run(context.Background())
	}()
}

// Detect reports the model on disk. It does not download.
func (s *Store) Detect(ctx context.Context) domain.SpeechModel {
	if err := ctx.Err(); err != nil {
		return s.blank(domain.SpeechModelMissing)
	}
	s.mu.Lock()
	if s.busy && s.have && (s.current.State == domain.SpeechModelDownloading || s.current.State == domain.SpeechModelVerifying) {
		cur := s.current
		s.mu.Unlock()
		return cur
	}
	s.mu.Unlock()
	if m, path, ok := s.accept(s.arionDir(), "arion"); ok {
		s.remember(path, m)
		return m
	}
	if m, path, ok := s.accept(s.ownDir(), "orb"); ok {
		s.remember(path, m)
		return m
	}
	if m, path, ok := s.acceptSpeechCache(); ok {
		s.remember(path, m)
		return m
	}
	m := s.blank(domain.SpeechModelMissing)
	s.remember("", m)
	return m
}

// File is the verified GGUF path, or "" when none is installed.
func (s *Store) File() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.file
}

func (s *Store) run(ctx context.Context) error {
	defer func() {
		s.mu.Lock()
		s.busy = false
		s.mu.Unlock()
	}()
	found := s.Detect(ctx)
	if found.State == domain.SpeechModelReady {
		s.emit(found, true)
		return nil
	}
	art := s.art()
	s.emit(s.progress(domain.SpeechModelDownloading, 0, art.Size, ""), true)
	partial := filepath.Join(s.DataDir, "models", ".downloads", art.SHA256+".partial")
	if err := s.download(ctx, art, partial); err != nil {
		s.fail(err)
		return err
	}
	s.emit(s.progress(domain.SpeechModelVerifying, art.Size, art.Size, ""), true)
	sum, err := s.hash(partial)
	if err != nil || sum != art.SHA256 {
		_ = os.Remove(partial)
		err = errors.New(problemChecksum)
		s.fail(err)
		return err
	}
	if err := s.publish(art, partial, sum); err != nil {
		s.fail(err)
		return err
	}
	ready, _, ok := s.accept(s.ownDir(), "orb")
	if !ok {
		err = errors.New(problemSave)
		s.fail(err)
		return err
	}
	s.remember(filepath.Join(s.ownDir(), art.File), ready)
	s.emit(ready, true)
	return nil
}

func (s *Store) fail(err error) {
	m := s.blank(domain.SpeechModelFailed)
	m.Problem = application.UserText(s.userLang(), oneLine(err))
	s.remember("", m)
	s.emit(m, true)
}

func (s *Store) emit(m domain.SpeechModel, force bool) {
	s.mu.Lock()
	s.current = m
	s.have = true
	pub := s.Publish
	s.mu.Unlock()
	if pub == nil {
		return
	}
	s.send(pub, m, force)
}

func (s *Store) send(pub func(domain.SpeechModel), m domain.SpeechModel, force bool) {
	now := time.Now()
	if s.now != nil {
		now = s.now()
	}
	s.mu.Lock()
	if !force && !s.lastProgress.IsZero() && now.Sub(s.lastProgress) < progressEvery {
		s.mu.Unlock()
		return
	}
	s.lastProgress = now
	s.mu.Unlock()
	pub(m)
}

func (s *Store) progress(state domain.SpeechModelState, done, total int64, problem string) domain.SpeechModel {
	m := s.blank(state)
	m.Done, m.Total, m.Problem = done, total, problem
	return m
}

func (s *Store) blank(state domain.SpeechModelState) domain.SpeechModel {
	art := s.art()
	return domain.SpeechModel{ID: art.ID, Name: art.Name, SizeBytes: art.Size, State: state}
}

func (s *Store) art() Artifact {
	if s.Artifact.ID != "" {
		return s.Artifact
	}
	return Catalog()
}

func (s *Store) arionDir() string {
	if s.ArionDir != "" {
		return s.ArionDir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "Application Support", "Arion", "models", s.art().ID)
}

func (s *Store) ownDir() string {
	return filepath.Join(s.DataDir, "models", s.art().ID)
}

// acceptSpeechCache reuses a file previously pulled by the speech.cpp CLI into
// ~/Library/Caches/speech.cpp/models when its size and SHA-256 match the catalog.
func (s *Store) acceptSpeechCache() (domain.SpeechModel, string, bool) {
	s.verify.Lock()
	defer s.verify.Unlock()
	art := s.art()
	home, err := os.UserHomeDir()
	if err != nil || art.File == "" || art.SHA256 == "" {
		return domain.SpeechModel{}, "", false
	}
	path := filepath.Join(home, "Library", "Caches", "speech.cpp", "models", art.File)
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != art.Size {
		return domain.SpeechModel{}, "", false
	}
	sum, ok := s.cachedDigest(path, info)
	if !ok || sum != art.SHA256 {
		return domain.SpeechModel{}, "", false
	}
	ready := s.blank(domain.SpeechModelReady)
	ready.From = "orb"
	ready.Done, ready.Total = art.Size, art.Size
	return ready, path, true
}

func (s *Store) remember(path string, m domain.SpeechModel) {
	s.mu.Lock()
	s.file = path
	s.current, s.have = m, true
	s.mu.Unlock()
}

type marker struct {
	Artifact string            `json:"artifact"`
	Files    map[string]string `json:"files"`
}

// accept reports a verified directory. The file is hashed once per
// path+size+mtime and the digest is kept under Orb's data directory.
func (s *Store) accept(dir, from string) (domain.SpeechModel, string, bool) {
	s.verify.Lock()
	defer s.verify.Unlock()
	art := s.art()
	if dir == "" {
		return domain.SpeechModel{}, "", false
	}
	data, err := os.ReadFile(filepath.Join(dir, ".verified.json"))
	if err != nil {
		return domain.SpeechModel{}, "", false
	}
	var m marker
	if json.Unmarshal(data, &m) != nil || m.Artifact != art.ID {
		return domain.SpeechModel{}, "", false
	}
	if m.Files[art.File] != art.SHA256 {
		return domain.SpeechModel{}, "", false
	}
	path := filepath.Join(dir, art.File)
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != art.Size {
		return domain.SpeechModel{}, "", false
	}
	sum, ok := s.cachedDigest(path, info)
	if !ok || sum != art.SHA256 {
		return domain.SpeechModel{}, "", false
	}
	ready := s.blank(domain.SpeechModelReady)
	ready.From = from
	ready.Done, ready.Total = art.Size, art.Size
	return ready, path, true
}

type digestEntry struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Mtime  int64  `json:"mtime"`
	SHA256 string `json:"sha256"`
}

type digestCache struct {
	Entries []digestEntry `json:"entries"`
}

func (s *Store) cachedDigest(path string, info os.FileInfo) (string, bool) {
	mtime := info.ModTime().UnixNano()
	cachePath := s.digestPath()
	var cache digestCache
	if data, err := os.ReadFile(cachePath); err == nil {
		_ = json.Unmarshal(data, &cache)
	}
	for _, e := range cache.Entries {
		if e.Path == path && e.Size == info.Size() && e.Mtime == mtime && e.SHA256 != "" {
			return e.SHA256, true
		}
	}
	sum, err := s.hash(path)
	if err != nil {
		return "", false
	}
	kept := cache.Entries[:0]
	for _, e := range cache.Entries {
		if e.Path != path {
			kept = append(kept, e)
		}
	}
	kept = append(kept, digestEntry{Path: path, Size: info.Size(), Mtime: mtime, SHA256: sum})
	cache.Entries = kept
	if data, err := json.Marshal(cache); err == nil {
		if err := os.MkdirAll(filepath.Dir(cachePath), 0o700); err == nil {
			_ = os.WriteFile(cachePath, data, 0o600)
		}
	}
	return sum, true
}

func (s *Store) digestPath() string {
	return filepath.Join(s.DataDir, "models", s.art().ID+".digest.json")
}

func (s *Store) hash(path string) (string, error) {
	if s.hashFile != nil {
		return s.hashFile(path)
	}
	return hashFile(path)
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (s *Store) download(ctx context.Context, art Artifact, partial string) error {
	if err := os.MkdirAll(filepath.Dir(partial), 0o700); err != nil {
		return writeErr(err)
	}
	if info, err := os.Stat(partial); err == nil && info.Size() == art.Size {
		return nil
	}
	var last error
	for _, raw := range s.sources(art.URL) {
		err := s.fetch(ctx, raw, art.Size, partial)
		if err == nil {
			return nil
		}
		last = err
		if !retryable(err) || ctx.Err() != nil {
			return err
		}
	}
	if last == nil {
		last = errors.New(problemOffline)
	}
	return last
}

func (s *Store) sources(raw string) []string {
	mirrors := s.Mirrors
	if mirrors == nil {
		mirrors = s.art().Mirrors
	}
	u, err := url.Parse(raw)
	if err != nil || len(mirrors[u.Host]) == 0 {
		return []string{raw}
	}
	out := []string{raw}
	for _, host := range mirrors[u.Host] {
		v := *u
		v.Host = host
		out = append(out, v.String())
	}
	return out
}

func retryable(err error) bool {
	text := err.Error()
	return text == problemOffline
}

func (s *Store) fetch(ctx context.Context, raw string, size int64, partial string) error {
	offset := int64(0)
	if info, err := os.Stat(partial); err == nil && info.Size() > 0 && info.Size() < size {
		offset = info.Size()
	} else if err == nil && info.Size() > size {
		_ = os.Remove(partial)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return errors.New(problemOffline)
	}
	if offset > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(offset, 10)+"-")
	}
	resp, err := s.client().Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return errors.New("The speech model download stopped.")
		}
		return errors.New(problemOffline)
	}
	defer resp.Body.Close()
	flags := os.O_CREATE | os.O_WRONLY
	switch resp.StatusCode {
	case http.StatusOK:
		offset = 0
		flags |= os.O_TRUNC
	case http.StatusPartialContent:
		flags |= os.O_APPEND
	default:
		return errors.New(problemOffline)
	}
	file, err := os.OpenFile(partial, flags, 0o600)
	if err != nil {
		return writeErr(err)
	}
	defer file.Close()
	bufSize := s.readSize
	if bufSize <= 0 {
		bufSize = 256 * 1024
	}
	buf := make([]byte, bufSize)
	done := offset
	art := s.art()
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if done+int64(n) > size {
				_ = os.Remove(partial)
				return errors.New(problemChecksum)
			}
			if err := s.fault(); err != nil {
				return err
			}
			if _, err := file.Write(buf[:n]); err != nil {
				return writeErr(err)
			}
			done += int64(n)
			s.emit(s.progress(domain.SpeechModelDownloading, done, art.Size, ""), false)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			if ctx.Err() != nil {
				return errors.New("The speech model download stopped.")
			}
			return errors.New(problemOffline)
		}
	}
	if err := file.Close(); err != nil {
		return writeErr(err)
	}
	s.emit(s.progress(domain.SpeechModelDownloading, done, art.Size, ""), true)
	if done != size {
		return errors.New(problemOffline)
	}
	return nil
}

func (s *Store) fault() error {
	s.mu.Lock()
	err := s.writeErr
	s.writeErr = nil
	s.mu.Unlock()
	if err == nil {
		return nil
	}
	return writeErr(err)
}

func (s *Store) publish(art Artifact, partial, sum string) error {
	staging, err := os.MkdirTemp(filepath.Join(s.DataDir, "models"), ".staging-"+art.ID+"-")
	if err != nil {
		return writeErr(err)
	}
	defer os.RemoveAll(staging)
	dest := filepath.Join(staging, art.File)
	if err := os.Rename(partial, dest); err != nil {
		if err := copyFile(partial, dest); err != nil {
			return writeErr(err)
		}
		_ = os.Remove(partial)
	}
	body, err := json.Marshal(marker{Artifact: art.ID, Files: map[string]string{art.File: sum}})
	if err != nil {
		return errors.New(problemSave)
	}
	if err := os.WriteFile(filepath.Join(staging, ".verified.json"), body, 0o600); err != nil {
		return writeErr(err)
	}
	final := s.ownDir()
	retired := final + ".retired"
	_ = os.RemoveAll(retired)
	if _, err := os.Stat(final); err == nil {
		if err := os.Rename(final, retired); err != nil {
			return writeErr(err)
		}
	}
	// Rename of the staging directory must leave the marker in place, so
	// remove the deferred cleanup by renaming first and ignoring RemoveAll
	// of a path that no longer exists.
	if err := os.Rename(staging, final); err != nil {
		_ = os.Rename(retired, final)
		return writeErr(err)
	}
	_ = os.RemoveAll(retired)
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func (s *Store) client() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	return &http.Client{Transport: &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		ForceAttemptHTTP2:     true,
	}}
}

func writeErr(err error) error {
	if err == nil {
		return nil
	}
	if isNoSpace(err) {
		return errors.New(problemDisk)
	}
	return errors.New(problemSave)
}

func isNoSpace(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EFBIG) || errors.Is(err, syscall.EDQUOT)
}

func (s *Store) userLang() application.Language {
	if s == nil || s.Language == nil {
		return application.English
	}
	if s.Language() == application.SimplifiedChinese {
		return application.SimplifiedChinese
	}
	return application.English
}

func oneLine(err error) string {
	if err == nil {
		return problemSave
	}
	return err.Error()
}
