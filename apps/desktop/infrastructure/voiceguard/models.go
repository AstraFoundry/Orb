package voiceguard

import (
	"archive/tar"
	"bytes"
	"compress/bzip2"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	releases = "https://github.com/k2-fsa/sherpa-onnx/releases/download/"
	speaker  = "3dspeaker_speech_campplus_sv_zh_en_16k-common_advanced.onnx"
	silero   = "silero_vad.onnx"
	kws      = "sherpa-onnx-kws-zipformer-zh-en-3M-2025-12-20"
	chunk    = "-epoch-13-avg-2-chunk-8-left-64"
	encoder  = "encoder" + chunk + ".int8.onnx"
	decoder  = "decoder" + chunk + ".onnx"
	joiner   = "joiner" + chunk + ".onnx"
	tokens   = "tokens.txt"
)

var digests = map[string]string{
	speaker: "53cab20ba8f2eb2f6e2d89ecc18e88ef3222169b61b4419cbc13666744a4574b",
	silero:  "9e2449e1087496d8d4caba907f23e0bd3f78d91fa552479bb9c23ac09cbb1fd6",
	encoder: "2ca84d6bfe73e1ea3c9c49f600f7cad1c9ddd423c53c906b8bfe802444dd78d5",
	decoder: "63a22dd60f40fff082ac3e09afa507f6787da36df76ded2fbe145fa233e22c21",
	joiner:  "76f7a24ed0c08633af14b2ee377f747af880d3b65eeba2cd3f31f3380fb73e8d",
	tokens:  "2d3f32311f9b692b964da3c90e830258d3e78e013cb0c992dbfb15cd5a1a71b0",
}

func valid(dir, name string) bool {
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return err == nil && fmt.Sprintf("%x", h.Sum(nil)) == digests[name]
}

func download(ctx context.Context, path, digest string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releases+path, nil)
	if err != nil {
		return nil, fmt.Errorf("model request: %w", err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch model: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch model: HTTP %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 40<<20))
	if err != nil {
		return nil, fmt.Errorf("read model: %w", err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
		return nil, fmt.Errorf("invalid model checksum for %s", path)
	}
	return data, nil
}

func writePrivate(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("create directory: %w", err)
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".voice-*")
	if err != nil {
		return fmt.Errorf("create temporary file: %w", err)
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		return fmt.Errorf("install file: %w", err)
	}
	return nil
}

func prepare(ctx context.Context, dir string, restricted, wake bool) error {
	if !restricted && !wake {
		return nil
	}
	for name, path := range map[string]string{silero: "asr-models/", speaker: "speaker-recongition-models/"} {
		if (name == speaker && !restricted) || valid(dir, name) {
			continue
		}
		data, err := download(ctx, path+name, digests[name])
		if err != nil {
			return err
		}
		if err = writePrivate(filepath.Join(dir, name), data); err != nil {
			return err
		}
	}
	if !wake || (valid(dir, encoder) && valid(dir, decoder) && valid(dir, joiner) && valid(dir, tokens)) {
		return nil
	}
	data, err := download(ctx, "kws-models/"+kws+".tar.bz2", "68447f4fbc67e70eee3a93961f36e81e98f47aef73ce7e7ca00885c6cd3616a6")
	if err != nil {
		return err
	}
	return unpack(ctx, dir, tar.NewReader(bzip2.NewReader(bytes.NewReader(data))))
}

// Extract only the four pinned files, never an archive-supplied path.
func unpack(ctx context.Context, dir string, r *tar.Reader) error {
	needed := map[string]bool{encoder: true, decoder: true, joiner: true, tokens: true}
	for len(needed) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		h, err := r.Next()
		if err != nil {
			return fmt.Errorf("read keyword archive: %w", err)
		}
		name := strings.TrimPrefix(h.Name, kws+"/")
		if !needed[name] || h.Typeflag != tar.TypeReg {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(r, 6<<20))
		if err != nil {
			return fmt.Errorf("read keyword model: %w", err)
		}
		if fmt.Sprintf("%x", sha256.Sum256(b)) != digests[name] {
			return fmt.Errorf("invalid checksum for %s", name)
		}
		if err = writePrivate(filepath.Join(dir, name), b); err != nil {
			return err
		}
		delete(needed, name)
	}
	return nil
}
