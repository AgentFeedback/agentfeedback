package client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/agentfeedback/agentfeedback/v4/pkg/schema"
)

const (
	submissionsPath  = "/api/v1/submissions"
	responseLimit    = 48 << 20
	defaultTimeout   = 10 * time.Second
	defaultDialLimit = 2 * time.Second
)

const LocalURL = "http://local"

const LocalDestination = "local"

type Config struct {
	URL      string
	APIKey   string
	DataDir  string
	CacheDir string
	// docs/implementation-rules/pkg-client.md#retry-table
	HTTP *http.Client
	// docs/implementation-rules/pkg-client.md#local-destination
	Transport http.RoundTripper
	Now       func() time.Time
	Stderr    io.Writer
	Version   string
}

type Client struct {
	endpoint    string
	baseURL     string
	apiKey      string
	dataDir     string
	cacheDir    string
	http        *http.Client
	now         func() time.Time
	stderr      io.Writer
	version     string
	destination string
	local       bool
}

func New(cfg Config) (*Client, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.URL), "/")
	if cfg.Transport != nil {
		if cfg.HTTP != nil {
			return nil, errors.New("the Transport and HTTP settings are both set; give one")
		}
		if base == "" {
			base = LocalURL
		}
	}
	if base == "" {
		return nil, errors.New("AGENT_FEEDBACK_URL is not set; export it or run agentfeedback doctor --init")
	}
	u, err := url.Parse(base)
	if err != nil {
		return nil, fmt.Errorf("the server URL does not parse (%v); set AGENT_FEEDBACK_URL to a base URL like https://host:8080", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("the server URL must start with http:// or https://; set AGENT_FEEDBACK_URL to a base URL like https://host:8080")
	}
	if u.Host == "" {
		return nil, errors.New("the server URL has no host; set AGENT_FEEDBACK_URL to a base URL like https://host:8080")
	}
	if u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("the server URL must not carry credentials, a query or a fragment; set AGENT_FEEDBACK_URL to the bare base URL")
	}
	if cfg.APIKey == "" {
		return nil, errors.New("AGENT_FEEDBACK_API_KEY is not set; export it or run agentfeedback doctor --init")
	}
	if strings.ContainsAny(cfg.APIKey, "\r\n") {
		return nil, errors.New("the API key contains a line break; set AGENT_FEEDBACK_API_KEY to the key alone")
	}
	if cfg.DataDir == "" {
		return nil, errors.New("the data directory is not set; set XDG_DATA_HOME or HOME")
	}
	if cfg.CacheDir == "" {
		return nil, errors.New("the cache directory is not set; set XDG_CACHE_HOME or HOME")
	}

	var hc http.Client
	if cfg.Transport != nil {
		hc = http.Client{Transport: cfg.Transport, Timeout: defaultTimeout}
	} else if cfg.HTTP != nil {
		hc = *cfg.HTTP
	} else {
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.Proxy = http.ProxyFromEnvironment
		t.DialContext = (&net.Dialer{Timeout: defaultDialLimit, KeepAlive: 30 * time.Second}).DialContext
		hc = http.Client{Transport: t, Timeout: defaultTimeout}
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	c := &Client{
		endpoint:    base + submissionsPath,
		baseURL:     base,
		apiKey:      cfg.APIKey,
		dataDir:     cfg.DataDir,
		cacheDir:    cfg.CacheDir,
		http:        &hc,
		now:         cfg.Now,
		stderr:      cfg.Stderr,
		version:     cfg.Version,
		destination: base,
		local:       cfg.Transport != nil,
	}
	if c.local {
		c.destination = LocalDestination
	}
	if c.now == nil {
		c.now = time.Now
	}
	if c.stderr == nil {
		c.stderr = io.Discard
	}

	return c, nil
}

func (c *Client) CredentialFingerprint() string {
	sum := sha256.Sum256([]byte(c.apiKey))
	return hex.EncodeToString(sum[:])
}

var errBody = errors.New("the submission is not one JSON object; send one JSON object")

// docs/implementation-rules/pkg-client.md#preparebody-mirrors-the-servers-decoder
const unknownKind = "unknown"

type member struct {
	raw        json.RawMessage
	start, end int64
}

// docs/implementation-rules/pkg-client.md#preparebody-mirrors-the-servers-decoder
func topLevel(body []byte, names ...string) (map[string]member, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, errBody
	}
	out := map[string]member{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, errBody
		}
		name, _ := tok.(string)
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, errBody
		}
		if slices.Contains(names, name) {
			end := dec.InputOffset()
			out[name] = member{raw: raw, start: end - int64(len(raw)), end: end}
		}
	}

	return out, nil
}

// docs/implementation-rules/pkg-client.md#preparebody-mirrors-the-servers-decoder
func PrepareBody(body []byte) (prepared []byte, kind, key string, err error) {
	trimmed := bytes.TrimLeft(body, " \t\r\n")
	if !json.Valid(body) || len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, "", "", errBody
	}
	members, err := topLevel(body, "kind", "key")
	if err != nil {
		return nil, "", "", err
	}

	kind = unknownKind
	if m, ok := members["kind"]; ok {
		var s string
		if json.Unmarshal(m.raw, &s) == nil {
			if t := schema.Token(s); t != "" {
				kind = t
			}
		}
	}

	m, ok := members["key"]
	if ok && string(m.raw) != "null" {
		var s string
		if json.Unmarshal(m.raw, &s) != nil {
			return nil, "", "", errors.New("key must be a string when given; fix it or leave key out to have one generated")
		}
		if key = schema.Trim(s); key != "" {
			return body, kind, key, nil
		}
	}

	key = uuid.NewString()
	quoted := `"` + key + `"`
	if ok {
		out := make([]byte, 0, len(body)+len(quoted))
		out = append(out, body[:m.start]...)
		out = append(out, quoted...)
		out = append(out, body[m.end:]...)

		return out, kind, key, nil
	}
	open := len(body) - len(trimmed)
	splice := `"key":` + quoted
	rest := bytes.TrimLeft(trimmed[1:], " \t\r\n")
	if len(rest) == 0 || rest[0] != '}' {
		splice += ","
	}
	out := make([]byte, 0, len(body)+len(splice))
	out = append(out, body[:open+1]...)
	out = append(out, splice...)
	out = append(out, body[open+1:]...)

	return out, kind, key, nil
}

func (c *Client) Submit(ctx context.Context, body []byte) Outcome {
	prepared, kind, key, err := PrepareBody(body)
	if err != nil {
		o := Outcome{Outcome: OutcomeRejected, Reason: "invalid_body", Message: err.Error()}
		c.echoBody(err.Error()+"; it was not sent", body)
		c.Log(o)

		return o
	}

	res := c.send(ctx, prepared, kind, key)
	now := c.now()
	o := Outcome{Kind: kind, Key: key, RequestID: res.requestID, Reason: res.reason, SessionID: SessionIDOf(prepared)}
	switch res.action {
	case actAccept:
		o.Outcome, o.ID, o.Reason = OutcomeSubmitted, res.id, ""
		if res.duplicate {
			o.Outcome = OutcomeDuplicate
		}
	case actRetry, actHold:
		e := c.newEntry(kind, key, prepared, now)
		e.Attempts = 1
		e.LastError = res.reason
		e.NotBefore = c.nextAttempt(now, 1, res)
		if err := c.writeEntry(SpoolDir(c.dataDir), newEntryName(now), e); err != nil {
			o.Outcome, o.Reason = OutcomeError, "spool_unwritable"
			o.Message = fmt.Sprintf("the spool directory %s is not writable (%v); fix its permissions and submit again", SpoolDir(c.dataDir), err)
			c.echoBody(o.Message, prepared)
		} else {
			o.Outcome = OutcomeSpooled
		}
	case actMismatch:
		o.Outcome, o.Message = OutcomeMismatch, res.message
	case actReject:
		o.Outcome, o.Message = OutcomeRejected, res.message
		e := c.newEntry(kind, key, prepared, now)
		e.Attempts = 1
		e.LastError = res.reason
		if err := c.writeRejected(newEntryName(now), e, res, now); err != nil {
			o.Reason = "rejected_unwritable"
			c.echoBody(fmt.Sprintf("the rejected directory %s is not writable (%v)", RejectedDir(c.dataDir), err), prepared)
		}
	}
	c.Log(o)

	return o
}

// docs/implementation-rules/pkg-client.md#local-destination
func (c *Client) nextAttempt(now time.Time, attempts int, res result) time.Time {
	if res.action != actRetry || c.local {
		return now.UTC()
	}

	return now.Add(backoff(attempts, res.retryAfter)).UTC()
}

func (c *Client) echoBody(why string, body []byte) {
	fmt.Fprintf(c.stderr, "agentfeedback: %s; the submission was NOT persisted and is echoed below for recovery\n", why)
	_, _ = c.stderr.Write(body)
	fmt.Fprintln(c.stderr)
}

// docs/implementation-rules/pkg-client.md#local-destination
func SpoolLocal(cfg Config, body []byte, reason string) Outcome {
	c := &Client{
		dataDir: cfg.DataDir, cacheDir: cfg.CacheDir, now: cfg.Now, stderr: cfg.Stderr, version: cfg.Version,
		destination: LocalDestination, local: true,
	}
	if c.now == nil {
		c.now = time.Now
	}
	if c.stderr == nil {
		c.stderr = io.Discard
	}
	prepared, kind, key, err := PrepareBody(body)
	if err != nil {
		o := Outcome{Outcome: OutcomeRejected, Reason: "invalid_body", Message: err.Error()}
		c.echoBody(err.Error()+"; it was not sent", body)
		c.Log(o)

		return o
	}
	now := c.now()
	o := Outcome{Outcome: OutcomeSpooled, Kind: kind, Key: key, Reason: reason, SessionID: SessionIDOf(prepared)}
	e := c.newEntry(kind, key, prepared, now)
	e.Attempts = 1
	e.LastError = reason
	if cfg.DataDir == "" {
		err = errors.New("the data directory is not set")
	} else {
		err = c.writeEntry(SpoolDir(c.dataDir), newEntryName(now), e)
	}
	if err != nil {
		o.Outcome, o.Reason = OutcomeError, "spool_unwritable"
		o.Message = fmt.Sprintf("the spool directory %s is not writable (%v); fix its permissions and submit again", SpoolDir(c.dataDir), err)
		c.echoBody(o.Message, prepared)
	}
	c.Log(o)

	return o
}
