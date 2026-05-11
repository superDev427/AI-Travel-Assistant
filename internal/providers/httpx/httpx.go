// Package httpx provides a shared *http.Client tuned for provider calls:
// reasonable timeouts, jittered exponential backoff, and bounded retries on
// transient failures (network errors, 429, 5xx).
//
// Centralising this means each provider client gets retry behaviour "for free"
// and tests can swap the transport for an httptest server without touching the
// retry policy.
package httpx

import (
	"context"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"time"
)

// New returns a client wired to the given base http.Client (so tests can pass
// httptest.Server.Client()). Pass nil for the default.
func New(base *http.Client) *Client {
	if base == nil {
		base = &http.Client{Timeout: 20 * time.Second}
	}
	return &Client{HTTP: base, MaxRetries: 3, BaseBackoff: 250 * time.Millisecond}
}

type Client struct {
	HTTP        *http.Client
	MaxRetries  int
	BaseBackoff time.Duration
}

// Do executes req with retries on transient errors. The body of req must be
// re-readable (e.g. *bytes.Reader) for retries to work — pass nil if no body.
func (c *Client) Do(ctx context.Context, req *http.Request) (*http.Response, error) {
	var lastErr error
	for attempt := 0; attempt <= c.MaxRetries; attempt++ {
		if attempt > 0 {
			// jittered exponential backoff: base * 2^(attempt-1) * [0.5, 1.5)
			d := c.BaseBackoff << (attempt - 1)
			jitter := time.Duration(rand.Int63n(int64(d)))
			wait := d/2 + jitter
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(wait):
			}
		}
		resp, err := c.HTTP.Do(req.WithContext(ctx))
		if err != nil {
			lastErr = err
			continue
		}
		// Retry on 429 and 5xx; drain body so the connection is reusable.
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("transient HTTP %d", resp.StatusCode)
			continue
		}
		return resp, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("request failed after %d retries", c.MaxRetries)
	}
	return nil, lastErr
}
