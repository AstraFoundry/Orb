package mcpicon

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/jpeg"
	"image/png"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

func TestRejectIconScheme(t *testing.T) {
	var hits int
	plain := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	defer plain.Close()
	log, sink := cleanLog(t)
	cases := []string{
		"javascript:alert(1)",
		"file:///tmp/a.png",
		plain.URL + "/a.png?token=secret-token",
		"ftp://example.com/a.png",
		"blob:https://example.com/aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",
		"ws://example.com/icon",
	}
	for _, src := range cases {
		got := Resolve(context.Background(), Source{ID: "c", Transport: "stdio", Log: log}, []Declared{{
			Src: src, MimeType: "image/png",
		}})
		if len(got) != 0 {
			t.Fatalf("kept %s", src)
		}
	}
	if hits != 0 {
		t.Fatalf("fetched a non-https icon %d times", hits)
	}
	sink.assertClean(t)
}

func TestRejectCredentialedIconURL(t *testing.T) {
	var hits int
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	defer srv.Close()
	u, err := url.Parse(srv.URL + "/icon.png")
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword("user", "secret-token")
	log, sink := cleanLog(t)
	got := Resolve(context.Background(), Source{
		ID: "c", Transport: "stdio", Client: srv.Client(), Log: log,
	}, []Declared{{Src: u.String(), MimeType: "image/png"}})
	if len(got) != 0 || hits != 0 {
		t.Fatalf("kept=%d hits=%d", len(got), hits)
	}
	sink.assertClean(t)
}

func TestRejectCrossOriginIcon(t *testing.T) {
	var hits int
	icon := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		_, _ = w.Write(pngBytes(t, 4, 4))
	}))
	defer icon.Close()
	got := Resolve(context.Background(), Source{
		ID: "c", Transport: "http", ServerURL: "https://mcp.example/mcp", Client: icon.Client(),
	}, []Declared{{Src: icon.URL + "/icon.png", MimeType: "image/png"}})
	if len(got) != 0 || hits != 0 {
		t.Fatalf("cross-origin icon kept=%d hits=%d", len(got), hits)
	}
	stdio := Resolve(context.Background(), Source{
		ID: "c", Transport: "stdio", Client: icon.Client(),
	}, []Declared{{Src: icon.URL + "/icon.png", MimeType: "image/png", Theme: "light"}})
	if len(stdio) != 1 || stdio[0].Theme != "light" || !strings.HasPrefix(stdio[0].Src, "data:image/png;base64,") {
		t.Fatalf("stdio https icon = %+v", stdio)
	}
}

func TestRejectRedirect(t *testing.T) {
	t.Run("origin", func(t *testing.T) {
		srv, client, rec := recordingServer(t, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://evil.example/stolen.png", http.StatusFound)
		})
		got := Resolve(context.Background(), Source{
			ID: "c", Transport: "http", ServerURL: srv.URL, Client: client,
		}, []Declared{{Src: srv.URL + "/icon.png", MimeType: "image/png"}})
		if len(got) != 0 {
			t.Fatal("kept a redirected icon")
		}
		if hosts := rec.snapshot(); len(hosts) != 1 || hosts[0] != hostOf(srv.URL) {
			t.Fatalf("requests = %v", hosts)
		}
	})
	t.Run("scheme", func(t *testing.T) {
		var srv *httptest.Server
		var client *http.Client
		var rec *recordRT
		srv, client, rec = recordingServer(t, func(w http.ResponseWriter, r *http.Request) {
			u, _ := url.Parse(srv.URL)
			http.Redirect(w, r, "http://"+u.Host+"/icon.png", http.StatusFound)
		})
		got := Resolve(context.Background(), Source{
			ID: "c", Transport: "http", ServerURL: srv.URL, Client: client,
		}, []Declared{{Src: srv.URL + "/icon.png", MimeType: "image/png"}})
		if len(got) != 0 {
			t.Fatal("kept a scheme-changing redirect")
		}
		if hosts := rec.snapshot(); len(hosts) != 1 {
			t.Fatalf("requests = %v", hosts)
		}
	})
}

func TestSameOriginRedirect(t *testing.T) {
	body := pngBytes(t, 6, 6)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/icon.png" {
			http.Redirect(w, r, "/final.png", http.StatusFound)
			return
		}
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Errorf("redirect carried credentials: %v", r.Header)
		}
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	got := Resolve(context.Background(), Source{
		ID: "c", Transport: "http", ServerURL: srv.URL, Client: srv.Client(),
	}, []Declared{{Src: srv.URL + "/icon.png", MimeType: "image/png", Sizes: []string{"6x6"}, Theme: "light"}})
	if len(got) != 1 || got[0].Theme != "light" || len(got[0].Sizes) != 1 || got[0].Sizes[0] != "6x6" {
		t.Fatalf("icons = %+v", got)
	}
}

func TestIconFetchOmitsCredentials(t *testing.T) {
	body := pngBytes(t, 8, 8)
	var auth, cookie, method string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		cookie = r.Header.Get("Cookie")
		method = r.Method
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	client := srv.Client()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	jar.SetCookies(u, []*http.Cookie{{Name: "session", Value: "secret-cookie"}})
	client.Jar = jar
	got := Resolve(context.Background(), Source{
		ID: "c", Transport: "http", ServerURL: srv.URL, Client: client,
	}, []Declared{{Src: srv.URL + "/icon.png", MimeType: "image/png"}})
	if auth != "" || cookie != "" {
		t.Fatalf("auth %q cookie %q", auth, cookie)
	}
	if method != http.MethodGet || len(got) != 1 {
		t.Fatalf("method %s icons %d", method, len(got))
	}
}

func TestIconSizeCap(t *testing.T) {
	png := pngBytes(t, 1, 1)
	blob := append(append([]byte{}, png...), bytes.Repeat([]byte{0}, maxIconBytes)...)
	if len(blob) <= maxIconBytes {
		t.Fatal("fixture is within the cap")
	}
	var hits int
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		_, _ = w.Write(blob)
	}))
	defer srv.Close()
	got := Resolve(context.Background(), Source{
		ID: "c", Transport: "http", ServerURL: srv.URL, Client: srv.Client(),
	}, []Declared{{Src: srv.URL + "/big.png", MimeType: "image/png"}})
	if len(got) != 0 || hits != 1 {
		t.Fatalf("kept=%d hits=%d", len(got), hits)
	}

	over := Resolve(context.Background(), Source{Transport: "stdio"}, []Declared{{
		Src: dataOf("image/png", blob), MimeType: "image/png",
	}})
	if len(over) != 0 {
		t.Fatal("data uri over the cap was kept")
	}
	wide := Resolve(context.Background(), Source{Transport: "stdio"}, []Declared{{
		Src: dataOf("image/png", pngBytes(t, 1025, 1)), MimeType: "image/png",
	}})
	if len(wide) != 0 {
		t.Fatal("1025px icon was kept")
	}
	okEdge := Resolve(context.Background(), Source{Transport: "stdio"}, []Declared{{
		Src: dataOf("image/png", pngBytes(t, 1024, 1)), MimeType: "image/png",
	}})
	if len(okEdge) != 1 {
		t.Fatal("1024px icon was dropped")
	}
	wideWebP := Resolve(context.Background(), Source{Transport: "stdio"}, []Declared{{
		Src: dataOf("image/webp", tinyWebP(1025, 1)), MimeType: "image/webp",
	}})
	if len(wideWebP) != 0 {
		t.Fatal("wide webp was kept")
	}
	okWebP := Resolve(context.Background(), Source{Transport: "stdio"}, []Declared{{
		Src: dataOf("image/webp", tinyWebP(16, 16)), MimeType: "image/webp", Theme: "dark",
	}})
	if len(okWebP) != 1 || okWebP[0].MimeType != "image/webp" || okWebP[0].Theme != "dark" {
		t.Fatalf("webp = %+v", okWebP)
	}
}

func TestIconMagicMismatch(t *testing.T) {
	jpegBody := jpegBytes(t, 4, 4)
	pngBody := pngBytes(t, 4, 4)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		if strings.HasSuffix(r.URL.Path, "jpeg-as-png") {
			_, _ = w.Write(jpegBody)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write(jpegBody)
	}))
	defer srv.Close()
	bad := Resolve(context.Background(), Source{
		ID: "c", Transport: "http", ServerURL: srv.URL, Client: srv.Client(),
	}, []Declared{{Src: srv.URL + "/jpeg-as-png", MimeType: "image/png"}})
	if len(bad) != 0 {
		t.Fatal("jpeg declared as png was kept")
	}
	ok := Resolve(context.Background(), Source{
		ID: "c", Transport: "http", ServerURL: srv.URL, Client: srv.Client(),
	}, []Declared{{Src: srv.URL + "/jpeg", MimeType: "image/jpeg"}})
	if len(ok) != 1 || ok[0].MimeType != "image/jpeg" || !strings.HasPrefix(ok[0].Src, "data:image/jpeg;base64,") {
		t.Fatalf("sniffed jpeg = %+v", ok)
	}
	jpgAlias := Resolve(context.Background(), Source{Transport: "stdio"}, []Declared{{
		Src: dataOf("image/jpg", jpegBody), MimeType: "image/jpg",
	}})
	if len(jpgAlias) != 1 || jpgAlias[0].MimeType != "image/jpeg" {
		t.Fatalf("jpg alias = %+v", jpgAlias)
	}
	_ = pngBody
}

func TestRejectMaliciousSVG(t *testing.T) {
	cases := []string{
		`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg"><foreignObject width="10" height="10"></foreignObject></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg"><image href="https://evil.example/a.png"/></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"><image xlink:href="https://evil.example/a.png"/></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg" width="2000" height="10"></svg>`,
	}
	for _, body := range cases {
		got := Resolve(context.Background(), Source{Transport: "stdio"}, []Declared{{
			Src: dataOf("image/svg+xml", []byte(body)), MimeType: "image/svg+xml",
		}})
		if len(got) != 0 {
			t.Fatalf("kept %s", body)
		}
	}
}

func TestIconThemeAndSizesPreserved(t *testing.T) {
	body := `<?xml version="1.0"?>
<svg xmlns="http://www.w3.org/2000/svg" width="48" height="48">
  <use href="#mark"/>
  <circle id="mark" cx="24" cy="24" r="10"/>
</svg>`
	got := Resolve(context.Background(), Source{Transport: "stdio"}, []Declared{{
		Src:      dataOf("image/svg+xml", []byte(body)),
		MimeType: "image/svg+xml",
		Sizes:    []string{"48x48", "any"},
		Theme:    "dark",
	}})
	if len(got) != 1 {
		t.Fatalf("icons = %+v", got)
	}
	if got[0].Theme != "dark" || len(got[0].Sizes) != 2 || got[0].Sizes[0] != "48x48" || got[0].Sizes[1] != "any" {
		t.Fatalf("theme/sizes = %+v", got[0])
	}
	if got[0].MimeType != "image/svg+xml" || !strings.HasPrefix(got[0].Src, "data:image/svg+xml;base64,") {
		t.Fatalf("src = %s", got[0].Src[:40])
	}
}

func TestCacheHit(t *testing.T) {
	var hits int
	body := pngBytes(t, 5, 5)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	cache := &Cache{Dir: t.TempDir()}
	declared := []Declared{{
		Src: srv.URL + "/icon.png", MimeType: "image/png", Sizes: []string{"48x48"}, Theme: "light",
	}}
	src := Source{ID: "mcp:local:demo", Transport: "http", ServerURL: srv.URL, Client: srv.Client()}
	first := cache.Icons(context.Background(), "mcp:local:demo", src, declared)
	second := cache.Icons(context.Background(), "mcp:local:demo", src, declared)
	if hits != 1 {
		t.Fatalf("fetches = %d", hits)
	}
	if len(first) != 1 || len(second) != 1 || first[0].Src != second[0].Src || second[0].Theme != "light" || second[0].Sizes[0] != "48x48" {
		t.Fatalf("first %+v second %+v", first, second)
	}
	changed := []Declared{{
		Src: srv.URL + "/other.png", MimeType: "image/png", Sizes: []string{"96x96"}, Theme: "dark",
	}}
	third := cache.Icons(context.Background(), "mcp:local:demo", src, changed)
	if hits != 2 || len(third) != 1 || third[0].Theme != "dark" || third[0].Sizes[0] != "96x96" {
		t.Fatalf("refresh hits=%d icons=%+v", hits, third)
	}
}

type recordRT struct {
	base  http.RoundTripper
	mu    sync.Mutex
	hosts []string
}

func (r *recordRT) RoundTrip(req *http.Request) (*http.Response, error) {
	r.mu.Lock()
	r.hosts = append(r.hosts, req.URL.Scheme+"://"+req.URL.Host)
	r.mu.Unlock()
	return r.base.RoundTrip(req)
}

func (r *recordRT) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.hosts...)
}

func recordingServer(t *testing.T, h http.HandlerFunc) (*httptest.Server, *http.Client, *recordRT) {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	client := srv.Client()
	rec := &recordRT{base: client.Transport}
	client.Transport = rec
	return srv, client, rec
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func jpegBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, w, h)), &jpeg.Options{Quality: 40}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func tinyWebP(w, h int) []byte {
	payload := make([]byte, 10)
	payload[4] = byte(w - 1)
	payload[5] = byte((w - 1) >> 8)
	payload[6] = byte((w - 1) >> 16)
	payload[7] = byte(h - 1)
	payload[8] = byte((h - 1) >> 8)
	payload[9] = byte((h - 1) >> 16)
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(4+8+len(payload)))
	buf.WriteString("WEBPVP8X")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(payload)))
	buf.Write(payload)
	return buf.Bytes()
}

func dataOf(mime string, blob []byte) string {
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(blob)
}

type captureHandler struct {
	t    *testing.T
	mu   sync.Mutex
	text []string
}

func cleanLog(t *testing.T) (*slog.Logger, *captureHandler) {
	t.Helper()
	h := &captureHandler{t: t}
	return slog.New(h), h
}

func (c *captureHandler) Enabled(context.Context, slog.Level) bool { return true }

func (c *captureHandler) Handle(_ context.Context, r slog.Record) error {
	var b strings.Builder
	b.WriteString(r.Message)
	r.Attrs(func(a slog.Attr) bool {
		b.WriteByte(' ')
		b.WriteString(a.Key)
		b.WriteByte('=')
		b.WriteString(a.Value.String())
		return true
	})
	c.mu.Lock()
	c.text = append(c.text, b.String())
	c.mu.Unlock()
	return nil
}

func (c *captureHandler) WithAttrs([]slog.Attr) slog.Handler { return c }
func (c *captureHandler) WithGroup(string) slog.Handler      { return c }

func (c *captureHandler) assertClean(t *testing.T) {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, line := range c.text {
		if strings.Contains(line, "://") || strings.Contains(line, "data:") || strings.Contains(line, "secret") {
			t.Fatalf("log leaked: %s", line)
		}
	}
}
