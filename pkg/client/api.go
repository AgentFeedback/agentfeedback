package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"
)

type Response struct {
	Status      int
	Body        []byte
	RequestID   string
	ContentType string
	RetryAfter  string
}

// docs/implementation-rules/pkg-client.md#retry-table
type APIError struct {
	Status      int
	Code        string
	Message     string
	RequestID   string
	Details     []json.RawMessage
	Location    string
	ContentType string
	RetryAfter  string
}

func (e *APIError) Error() string {
	msg := fmt.Sprintf("HTTP %d", e.Status)
	if e.Location != "" {
		msg += " to " + e.Location
	}
	if e.Message != "" {
		msg += ": " + e.Message
	}
	if e.RequestID != "" {
		msg += " (request id " + e.RequestID + ")"
	}

	return msg
}

type TransportError struct{ Err error }

func (e *TransportError) Error() string { return e.Err.Error() }
func (e *TransportError) Unwrap() error { return e.Err }

var ErrTooLarge = errors.New("the response is larger than 48 MiB")

// docs/implementation-rules/pkg-client.md#streaming
var streamIdle = 60 * time.Second

func (c *Client) newRequest(ctx context.Context, method, path string, query url.Values, contentType string, body []byte) (*http.Request, error) {
	target := c.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("X-Api-Key", c.apiKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "agentfeedback/"+c.version)
	if body != nil {
		req.Header.Set("Content-Type", contentType)
	}

	return req, nil
}

func (c *Client) Do(ctx context.Context, method, path string, query url.Values, body []byte) (*Response, error) {
	return c.Send(ctx, method, path, query, "application/json", body)
}

func (c *Client) Send(ctx context.Context, method, path string, query url.Values, contentType string, body []byte) (*Response, error) {
	req, err := c.newRequest(ctx, method, path, query, contentType, body)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, &TransportError{Err: err}
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, responseLimit+1))
	if err != nil {
		return nil, &TransportError{Err: err}
	}
	if len(raw) > responseLimit {
		return nil, fmt.Errorf("%s %s: %w", method, path, ErrTooLarge)
	}
	rid := resp.Header.Get("X-Request-Id")
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, apiError(resp, rid, raw)
	}

	return &Response{
		Status: resp.StatusCode, Body: raw, RequestID: rid,
		ContentType: resp.Header.Get("Content-Type"), RetryAfter: resp.Header.Get("Retry-After"),
	}, nil
}

// docs/implementation-rules/pkg-client.md#streaming
func (c *Client) Stream(ctx context.Context, path string, query url.Values) (body io.ReadCloser, requestID string, err error) {
	ctx, cancel := context.WithCancel(ctx)
	wd := &watchdog{cancel: cancel, idle: streamIdle}
	wd.timer = time.AfterFunc(wd.idle, wd.fire)
	fail := func(err error) (io.ReadCloser, string, error) {
		wd.timer.Stop()
		cancel()

		return nil, "", err
	}
	req, err := c.newRequest(ctx, http.MethodGet, path, query, "", nil)
	if err != nil {
		return fail(err)
	}
	hc := *c.http
	hc.Timeout = 0
	resp, err := hc.Do(req)
	if err != nil {
		return fail(wd.transport(err))
	}
	rid := resp.Header.Get("X-Request-Id")
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, responseLimit))
		_ = resp.Body.Close()
		_, _, err := fail(apiError(resp, rid, raw))

		return nil, rid, err
	}
	wd.body = resp.Body

	return wd, rid, nil
}

type watchdog struct {
	body   io.ReadCloser
	cancel context.CancelFunc
	idle   time.Duration
	timer  *time.Timer
	fired  atomic.Bool
}

func (w *watchdog) fire() {
	w.fired.Store(true)
	w.cancel()
}

func (w *watchdog) transport(err error) error {
	if w.fired.Load() {
		err = fmt.Errorf("no data arrived for %s", w.idle)
	}

	return &TransportError{Err: err}
}

func (w *watchdog) Read(p []byte) (int, error) {
	n, err := w.body.Read(p)
	if n > 0 {
		w.timer.Reset(w.idle)
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return n, w.transport(err)
	}

	return n, err
}

func (w *watchdog) Close() error {
	w.timer.Stop()
	err := w.body.Close()
	w.cancel()

	return err
}

func apiError(resp *http.Response, rid string, raw []byte) *APIError {
	var p struct {
		Error string `json:"error"`
		problem
	}
	_ = json.Unmarshal(raw, &p)
	if rid == "" {
		rid = p.RequestID
	}

	return &APIError{
		Status: resp.StatusCode, Code: p.Error, Message: p.Message, RequestID: rid, Details: p.Details,
		Location:    resp.Header.Get("Location"),
		ContentType: resp.Header.Get("Content-Type"), RetryAfter: resp.Header.Get("Retry-After"),
	}
}
