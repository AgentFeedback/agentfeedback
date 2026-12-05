package ui

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/agentfeedback/agentfeedback/v4/internal/sessions"
	"github.com/agentfeedback/agentfeedback/v4/pkg/client"
)

type Source interface {
	Do(ctx context.Context, method, path string, query url.Values, body []byte) (*client.Response, error)
}

type Config struct {
	Source         Source
	SessionsStatus func(context.Context) (sessions.StatusOutput, error)
	Token          string
	Addr           string
	Mode           string
	Now            func() time.Time
}

// docs/security.md#access-and-network
const CSP = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'"

//go:embed templates/*.html static/*
var assets embed.FS

func NewToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}

	return base64.RawURLEncoding.EncodeToString(b), nil
}

type handler struct {
	src            Source
	sessionsStatus func(context.Context) (sessions.StatusOutput, error)
	token          string
	hosts          []string
	origins        []string
	mode           string
	now            func() time.Time
	pages          map[string]*template.Template
}

func New(cfg Config) (http.Handler, error) {
	if cfg.Source == nil {
		return nil, errors.New("ui: no source")
	}
	if len(cfg.Token) < 16 {
		return nil, errors.New("ui: token too short")
	}
	host, port, err := net.SplitHostPort(cfg.Addr)
	if err != nil {
		return nil, fmt.Errorf("ui: address %q: %w", cfg.Addr, err)
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return nil, fmt.Errorf("ui: address %q is not a loopback IP", cfg.Addr)
	}
	if p, err := strconv.Atoi(port); err != nil || p <= 0 {
		return nil, fmt.Errorf("ui: address %q has no bound port", cfg.Addr)
	}
	hosts := []string{net.JoinHostPort(ip.String(), port), net.JoinHostPort("localhost", port)}
	h := &handler{src: cfg.Source, sessionsStatus: cfg.SessionsStatus, token: cfg.Token, hosts: hosts, mode: cfg.Mode, now: cfg.Now}
	for _, a := range hosts {
		h.origins = append(h.origins, "http://"+a)
	}
	if h.now == nil {
		h.now = time.Now
	}
	if h.pages, err = parsePages(); err != nil {
		return nil, err
	}

	return h, nil
}

func parsePages() (map[string]*template.Template, error) {
	pages := map[string]*template.Template{}
	for _, name := range []string{"queue", "record", "stats", "sessions", "error"} {
		t, err := template.New("layout.html").Funcs(funcs).ParseFS(assets, "templates/layout.html", "templates/"+name+".html")
		if err != nil {
			return nil, fmt.Errorf("ui: template %s: %w", name, err)
		}
		pages[name] = t
	}

	return pages, nil
}

func setHeaders(w http.ResponseWriter) {
	hd := w.Header()
	hd.Set("Cache-Control", "no-store")
	hd.Set("Content-Security-Policy", CSP)
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Referrer-Policy", "no-referrer")
}

// docs/implementation-rules/internal-ui.md#request-checks
func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	setHeaders(w)
	if !contains(h.hosts, r.Host) {
		plain(w, r, http.StatusForbidden, "this page answers only on its loopback address")

		return
	}
	if o, ok := r.Header["Origin"]; ok && (len(o) != 1 || !contains(h.origins, o[0])) {
		plain(w, r, http.StatusForbidden, "cross-origin requests are refused")

		return
	}
	rest, ok := h.strip(r.URL.Path)
	if !ok {
		plain(w, r, http.StatusNotFound, "not found")

		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		h.fail(w, r, http.StatusMethodNotAllowed, "this page is read-only")

		return
	}
	switch {
	case rest == "":
		h.queue(w, r)
	case rest == "stats":
		h.stats(w, r)
	case rest == "sessions":
		h.sessions(w, r)
	case rest == "static/app.css":
		h.static(w, r, "app.css", "text/css; charset=utf-8")
	case rest == "static/app.js":
		h.static(w, r, "app.js", "text/javascript; charset=utf-8")
	case strings.HasPrefix(rest, "submissions/"):
		s := strings.TrimPrefix(rest, "submissions/")
		id, err := strconv.ParseInt(s, 10, 64)
		if !recordID.MatchString(s) || err != nil {
			h.fail(w, r, http.StatusNotFound, "not found")

			return
		}
		h.record(w, r, id)
	default:
		h.fail(w, r, http.StatusNotFound, "not found")
	}
}

// docs/implementation-rules/internal-ui.md#request-checks
func (h *handler) strip(path string) (string, bool) {
	n := len(h.token)
	if len(path) < n+2 || path[0] != '/' || path[n+1] != '/' {
		return "", false
	}
	if subtle.ConstantTimeCompare([]byte(path[1:n+1]), []byte(h.token)) != 1 {
		return "", false
	}

	return path[n+2:], true
}

var recordID = regexp.MustCompile(`^[1-9][0-9]*$`)

// docs/implementation-rules/internal-ui.md#request-checks
func plain(w http.ResponseWriter, r *http.Request, status int, msg string) {
	body := msg + "\n"
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(body))
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}

	return false
}

func (h *handler) static(w http.ResponseWriter, r *http.Request, name, ctype string) {
	b, err := fs.ReadFile(assets, "static/"+name)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)

		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	if r.Method != http.MethodHead {
		_, _ = w.Write(b)
	}
}

func (h *handler) get(ctx context.Context, path string, q url.Values) ([]byte, error) {
	res, err := h.src.Do(ctx, http.MethodGet, path, q, nil)
	if err != nil {
		return nil, err
	}

	return res.Body, nil
}

func (h *handler) upstream(w http.ResponseWriter, r *http.Request, err error) {
	var ae *client.APIError
	var te *client.TransportError
	switch {
	case errors.As(err, &ae):
		msg := ae.Message
		if msg == "" {
			msg = ae.Error()
		}
		status := ae.Status
		if status < 400 || status > 599 {
			status = http.StatusBadGateway
		}
		h.fail(w, r, status, msg)
	case errors.As(err, &te):
		h.fail(w, r, http.StatusBadGateway, "the API is unreachable: "+te.Error())
	default:
		h.fail(w, r, http.StatusInternalServerError, err.Error())
	}
}

func (h *handler) fail(w http.ResponseWriter, r *http.Request, status int, msg string) {
	h.render(w, r, status, "error", page{Title: http.StatusText(status), Data: errorView{Status: status, Message: msg}})
}

type page struct {
	Title string
	Base  string
	Mode  string
	Nav   string
	Data  any
}

func (h *handler) render(w http.ResponseWriter, r *http.Request, status int, name string, p page) {
	p.Base = "/" + h.token + "/"
	p.Mode = h.mode
	p.Nav = name
	var b strings.Builder
	if err := h.pages[name].Execute(&b, p); err != nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("template error\n"))

		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(b.Len()))
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(b.String()))
	}
}

type errorView struct {
	Status  int
	Message string
}
