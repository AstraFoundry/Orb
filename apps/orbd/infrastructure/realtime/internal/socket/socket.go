// Package socket owns the native providers' JSON WebSocket transport.
package socket

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/coder/websocket"
	"orb.local/core/realtime"
)

const setupTimeout = 12 * time.Second

type Link struct {
	ctx    context.Context
	cancel context.CancelFunc
	conn   *websocket.Conn
	events chan realtime.Event
	done   chan struct{}
}

func Open(ctx context.Context, endpoint string, headers http.Header, setup any, ready func([]byte) (bool, bool)) (*Link, error) {
	url, err := url.Parse(endpoint)
	if err != nil || url.Host == "" || (url.Scheme != "wss" && (url.Scheme != "ws" || (url.Hostname() != "localhost" && url.Hostname() != "127.0.0.1" && url.Hostname() != "::1"))) {
		return nil, errors.New("the voice provider WebSocket URL is invalid")
	}
	handshake, stop := context.WithTimeout(ctx, setupTimeout)
	defer stop()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	conn, _, err := websocket.Dial(handshake, url.String(), &websocket.DialOptions{HTTPHeader: headers, HTTPClient: client})
	if err != nil {
		// A WebSocket error can include the URL, which can carry credentials.
		return nil, errors.New("could not connect to the voice provider")
	}
	conn.SetReadLimit(8 << 20)
	ctx, cancel := context.WithCancel(ctx)
	link := &Link{ctx: ctx, cancel: cancel, conn: conn, events: make(chan realtime.Event, 64), done: make(chan struct{})}
	if err := link.write(handshake, setup); err == nil {
		for {
			_, message, err := conn.Read(handshake)
			if err != nil {
				break
			}
			ok, rejected := ready(message)
			if ok {
				return link, nil
			}
			if rejected {
				break
			}
		}
	}
	cancel()
	_ = conn.CloseNow()
	return nil, errors.New("the voice provider did not accept session setup")
}

func (l *Link) Events() <-chan realtime.Event { return l.events }
func (l *Link) Close() error                  { l.cancel(); <-l.done; return nil }

func (l *Link) Run(normalize func([]byte) []realtime.Event) {
	defer close(l.done)
	defer close(l.events)
	defer l.conn.CloseNow()
	defer l.cancel()
	for {
		_, frame, err := l.conn.Read(l.ctx)
		if err != nil {
			if l.ctx.Err() == nil {
				l.emit(realtime.Event{Kind: realtime.Error, Text: "The voice provider connection ended."})
			}
			return
		}
		for _, event := range normalize(frame) {
			if !l.emit(event) {
				return
			}
		}
	}
}

func (l *Link) emit(event realtime.Event) bool {
	select {
	case <-l.ctx.Done():
		return false
	case l.events <- event:
		return true
	}
}

func (l *Link) Write(payload any) error {
	return l.write(l.ctx, payload)
}

func (l *Link) write(ctx context.Context, payload any) error {
	message, err := json.Marshal(payload)
	if err != nil {
		return errors.New("could not encode the voice provider message")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if l.conn.Write(ctx, websocket.MessageText, message) != nil {
		return errors.New("could not write to the voice provider")
	}
	return nil
}
