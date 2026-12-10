package orbclient

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"syscall"
	"time"

	"orb.local/core/protocol"
)

type retireResult int

const (
	retireUnknown retireResult = iota
	retireBusy
	retireGone
)

const staleRecheck = 5 * time.Minute

// retireWait bounds how long a host waits after a daemon agrees to exit.
// A daemon that stays up is kept, so a second process is not started against the lock.
var retireWait = 5 * time.Second

func (c *Client) retire(endpoint protocol.Endpoint) retireResult {
	if c.opts.Retire != nil {
		return c.opts.Retire(endpoint)
	}
	return c.retireLive(endpoint)
}

func (c *Client) retireLive(endpoint protocol.Endpoint) retireResult {
	ctx, cancel := context.WithTimeout(c.ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1:"+strconv.Itoa(endpoint.Port)+protocol.LifecycleShutdown, nil)
	if err != nil {
		return retireUnknown
	}
	req.Header.Set("Authorization", "Bearer "+endpoint.Token)
	client := &http.Client{Transport: &http.Transport{Proxy: nil}}
	response, err := client.Do(req)
	if err != nil {
		return retireUnknown
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 256))
	if err != nil || response.StatusCode != http.StatusOK {
		return retireUnknown
	}
	var payload struct {
		Shutdown bool `json:"shutdown"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return retireUnknown
	}
	if !payload.Shutdown {
		return retireBusy
	}
	if c.waitRetired(endpoint) {
		return retireGone
	}
	return retireUnknown
}

func (c *Client) waitRetired(endpoint protocol.Endpoint) bool {
	deadline := time.Now().Add(retireWait)
	for {
		if processGone(endpoint.PID) {
			return true
		}
		current, err := protocol.ReadEndpoint(c.opts.Dir)
		if err != nil || current.PID != endpoint.PID {
			return true
		}
		if !time.Now().Before(deadline) || c.ctx.Err() != nil {
			return false
		}
		timer := time.NewTimer(20 * time.Millisecond)
		select {
		case <-c.ctx.Done():
			timer.Stop()
			return false
		case <-timer.C:
		}
	}
}

func processGone(pid int) bool {
	if pid < 1 {
		return false
	}
	return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}

func (c *Client) watchStale(ctx context.Context, cancel context.CancelFunc, endpoint protocol.Endpoint) {
	interval := c.opts.Recheck
	if interval <= 0 {
		interval = staleRecheck
	}
	timer := time.NewTimer(interval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if c.retire(endpoint) == retireGone {
				c.opts.Logger.Info("replaced a stale daemon after it became idle")
				cancel()
				return
			}
			timer.Reset(interval)
		}
	}
}
