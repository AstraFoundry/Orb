package speechmodel

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"orb.local/orbd/infrastructure/models"
)

const sileroURL = "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/silero_vad.onnx"

// EnsureSileroVAD downloads silero_vad.onnx into <dataDir>/models when
// models.Hearing() cannot find one on disk.
func EnsureSileroVAD(ctx context.Context, dataDir string, client *http.Client) error {
	if _, err := models.Hearing(); err == nil {
		return nil
	}
	if dataDir == "" {
		return fmt.Errorf("missing data directory for silero_vad.onnx")
	}
	destDir := filepath.Join(dataDir, "models")
	if err := os.MkdirAll(destDir, 0o700); err != nil {
		return fmt.Errorf("prepare models directory: %w", err)
	}
	dest := filepath.Join(destDir, "silero_vad.onnx")
	if st, err := os.Stat(dest); err == nil && !st.IsDir() && st.Size() > 0 {
		return nil
	}
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sileroURL, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("download silero_vad.onnx: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download silero_vad.onnx: HTTP %d", resp.StatusCode)
	}
	tmp := dest + ".partial"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, resp.Body)
	closeErr := f.Close()
	if err != nil || closeErr != nil || n == 0 {
		_ = os.Remove(tmp)
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		return fmt.Errorf("downloaded empty silero_vad.onnx")
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
