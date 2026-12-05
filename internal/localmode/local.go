// docs/implementation-rules/internal-localmode.md#routes-and-key
package localmode

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/agentfeedback/agentfeedback/v4/internal/api"
	"github.com/agentfeedback/agentfeedback/v4/internal/core"
	"github.com/agentfeedback/agentfeedback/v4/internal/mcp"
	"github.com/agentfeedback/agentfeedback/v4/internal/store"
)

// docs/implementation-rules/internal-localmode.md#routes-and-key
const Key = "local"

var Features = slices.DeleteFunc(slices.Clone(api.Features), func(f string) bool { return f == "mcp" })

type Target struct {
	db      *store.DB
	svc     *core.Service
	version string
	handler http.Handler
	path    string
	wg      sync.WaitGroup
}

// docs/implementation-rules/internal-localmode.md#database-file-modes
func Open(ctx context.Context, path, version string, stderr io.Writer) (*Target, error) {
	if stderr == nil {
		stderr = io.Discard
	}
	dir := filepath.Dir(path)
	_, dirErr := os.Stat(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create the data directory %s: %w", dir, err)
	}
	if errors.Is(dirErr, os.ErrNotExist) {
		tighten(dir, 0o700, stderr)
	}
	_, fileErr := os.Stat(path)
	created := errors.Is(fileErr, os.ErrNotExist)
	if created {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil && !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("create the database %s: %w", path, err)
		}
		if err == nil {
			_ = f.Close()
		}
	}
	db, err := store.Open(ctx, path)
	if err != nil {
		return nil, err
	}
	if created {
		for _, p := range Sidecars(path) {
			tighten(p, 0o600, stderr)
		}
	}
	svc := core.New(db, core.Config{Version: version, Features: Features})
	srv := api.New(api.Config{Service: svc, DB: db, APIKey: Key, NoMCP: true, NoMetrics: true, NoHealth: true})

	return &Target{db: db, svc: svc, version: version, handler: srv.Handler(), path: path}, nil
}

func (t *Target) MCPServer(sessions mcp.Sessions, from mcp.ContextFrom) (*sdk.Server, error) {
	return mcp.NewServer(mcp.Config{Service: t.svc, ErrorBody: api.ToolErrorBody, CallContext: api.WithNewRequestID,
		Sessions: sessions, ContextFrom: from}, "", "", t.version)
}

func (t *Target) DB() *store.DB { return t.db }

func (t *Target) Path() string { return t.path }

func Sidecars(path string) []string { return []string{path, path + "-wal", path + "-shm"} }

func tighten(path string, mode os.FileMode, stderr io.Writer) {
	if err := os.Chmod(path, mode); err != nil && !errors.Is(err, os.ErrNotExist) {
		fmt.Fprintf(stderr, "agentfeedback: warning: cannot make %s owner-only (%v); run chmod %o %s\n", path, err, mode, path)
	}
}

func (t *Target) Close() error {
	t.wg.Wait()

	return t.db.Close()
}

// docs/implementation-rules/internal-localmode.md#in-process-transport
func (t *Target) Transport() http.RoundTripper { return &transport{h: t.handler, wg: &t.wg} }

type transport struct {
	h  http.Handler
	wg *sync.WaitGroup
}

func (tr *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	pr, pw := io.Pipe()
	w := &responseWriter{header: http.Header{}, pw: pw, ready: make(chan struct{})}
	done := make(chan struct{})
	tr.wg.Add(1)
	go func() {
		defer tr.wg.Done()
		defer close(done)
		if req.Body != nil {
			defer func() { _ = req.Body.Close() }()
		}
		defer func() {
			if rec := recover(); rec != nil {
				w.abort(fmt.Errorf("handler panic: %v", rec))
			}
		}()
		tr.h.ServeHTTP(w, req)
		w.finish()
	}()
	// docs/implementation-rules/internal-localmode.md#in-process-transport
	body := &contextBody{pr: pr, ctx: req.Context(), closed: make(chan struct{})}
	go func() {
		select {
		case <-req.Context().Done():
			_ = pr.CloseWithError(req.Context().Err())
		case <-body.closed:
		case <-done:
		}
	}()
	select {
	case <-w.ready:
	case <-req.Context().Done():
		_ = body.Close()

		return nil, req.Context().Err()
	}
	if w.err != nil {
		_ = body.Close()

		return nil, w.err
	}

	return &http.Response{
		Status:        fmt.Sprintf("%d %s", w.status, http.StatusText(w.status)),
		StatusCode:    w.status,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        w.sent,
		Body:          body,
		ContentLength: -1,
		Request:       req,
	}, nil
}

// docs/implementation-rules/internal-localmode.md#in-process-transport
type contextBody struct {
	pr     *io.PipeReader
	ctx    context.Context
	closed chan struct{}
	once   sync.Once
}

func (b *contextBody) Read(p []byte) (int, error) {
	n, err := b.pr.Read(p)
	if errors.Is(err, io.ErrClosedPipe) && b.ctx.Err() != nil {
		return n, b.ctx.Err()
	}

	return n, err
}

func (b *contextBody) Close() error {
	b.once.Do(func() { close(b.closed) })

	return b.pr.Close()
}

type responseWriter struct {
	header http.Header
	// docs/implementation-rules/internal-localmode.md#in-process-transport
	sent   http.Header
	status int
	pw     *io.PipeWriter
	ready  chan struct{}
	once   sync.Once
	err    error
}

func (w *responseWriter) Header() http.Header { return w.header }

func (w *responseWriter) WriteHeader(code int) {
	w.once.Do(func() {
		w.status = code
		w.sent = w.header.Clone()
		close(w.ready)
	})
}

func (w *responseWriter) Write(b []byte) (int, error) {
	w.WriteHeader(http.StatusOK)

	return w.pw.Write(b)
}

func (w *responseWriter) Flush() {}

func (w *responseWriter) finish() {
	w.WriteHeader(http.StatusOK)
	_ = w.pw.Close()
}

func (w *responseWriter) abort(err error) {
	w.once.Do(func() {
		w.err = err
		close(w.ready)
	})
	_ = w.pw.CloseWithError(err)
}

var ErrNoDatabase = errors.New("no local database")

func Stat(path string) error {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return ErrNoDatabase
	}
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("%s is a directory", path)
	}

	return nil
}
