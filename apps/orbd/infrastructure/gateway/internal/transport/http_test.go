package transport

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestURLRejectsUnsafeEndpoints(t *testing.T) {
	for _, raw := range []string{"", "example.com", "ftp://example.com", "http://user:pass@example.com/x", "http://example.com/x#frag"} {
		if _, err := URL(raw); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	got, err := URL("https://example.com/agent")
	if err != nil || got.Host != "example.com" {
		t.Fatalf("url = %v %v", got, err)
	}
}

func TestSSEKeepsEventIDs(t *testing.T) {
	body := "id: 2\ndata: {\"n\":1}\n\n: comment\ndata: {\"n\":2}\ndata: {\"n\":3}\n\n"
	var got []string
	err := SSE(strings.NewReader(body), func(id string, data []byte) (bool, error) {
		got = append(got, id+"="+string(data))
		return len(got) == 2, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != `2={"n":1}` || got[1] != `={"n":2}`+"\n"+`{"n":3}` {
		t.Fatalf("events = %#v", got)
	}
	err = SSE(strings.NewReader("data: {}\n\n"), func(string, []byte) (bool, error) { return false, nil })
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("eof = %v", err)
	}
}

func TestClientDoesNotFollowRedirects(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/next" {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.Redirect(w, r, "/next", http.StatusFound)
	}))
	defer server.Close()
	err := Client{}.JSON(context.Background(), http.MethodGet, server.URL+"/go", nil, nil, nil)
	var status StatusError
	if !errors.As(err, &status) || status != http.StatusFound {
		t.Fatalf("redirect err = %v", err)
	}
}
