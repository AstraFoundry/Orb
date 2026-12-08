package ttsworker

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWorkerStreamsPCMChunks(t *testing.T) {
	pcm := make([]byte, 8)
	samples := []int16{16384, -16384, 8192, -8192}
	for i, s := range samples {
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(s))
	}
	b64 := base64.StdEncoding.EncodeToString(pcm)

	script := filepath.Join(t.TempDir(), "fake-speech")
	body := `#!/bin/sh
echo '{"type":"ready","protocol":3,"model":{"sample_rate":24000}}'
while IFS= read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/.*"id":"\([^"]*\)".*/\1/p')
  case "$line" in
    *'"type":"synthesize"'*)
      printf '{"type":"chunk","id":"%s","seq":0,"pcm":"` + b64 + `"}\n' "$id"
      printf '{"type":"end","id":"%s","stop":"complete"}\n' "$id"
      ;;
  esac
done
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	eng, err := Start(ctx, script, "/tmp/fake.gguf")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer eng.Close()

	ch, err := eng.Synthesize(ctx, "Hello Orb", "en", "ryan")
	if err != nil {
		t.Fatalf("Synthesize: %v", err)
	}
	var got []float32
	for chunk := range ch {
		got = append(got, chunk...)
	}
	if len(got) != 4 {
		t.Fatalf("got %d samples, want 4", len(got))
	}
	if got[0] < 0.49 || got[0] > 0.51 || got[1] > -0.49 || got[1] < -0.51 {
		t.Fatalf("unexpected sample values: %v", got)
	}
}
