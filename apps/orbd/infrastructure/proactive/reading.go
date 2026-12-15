package proactive

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

// ReadSource reuses the watcher's text extraction but never consumes a work
// watch's change cursor. The grant is for one URL, including the exact path.
func ReadSource(ctx context.Context, src string) (string, error) {
	tr := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil || port != "443" {
			return nil, errors.New("invalid source port")
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		for _, ip := range ips {
			ip = ip.Unmap()
			if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip) {
				continue
			}
			return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		}
		return nil, errors.New("source is not public")
	}}
	client := http.Client{Transport: tr, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil || req.URL.Scheme != "https" || req.URL.User != nil {
		return "", errors.New("invalid source")
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	mime := resp.Header.Get("Content-Type")
	if resp.StatusCode != http.StatusOK || !(strings.HasPrefix(mime, "text/") || strings.Contains(mime, "xml")) {
		return "", errors.New("unavailable source")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return "", err
	}
	text := []rune(readable(string(data)))
	return string(text[:min(14000, len(text))]), nil
}
