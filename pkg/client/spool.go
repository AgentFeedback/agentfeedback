package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	// docs/implementation-rules/pkg-client.md#spool-ownership-and-binding
	entryPrefix    = "af1-"
	entrySuffix    = ".json"
	inflightMarker = ".json.inflight-"
	tempPrefix     = ".tmp-"
	tempMaxAge     = 24 * time.Hour

	inflightStale  = time.Minute
	frictionMaxAge = 20 * time.Hour
	entryMaxAge    = 30 * 24 * time.Hour
	rejectedMaxAge = 30 * 24 * time.Hour
	responseKeep   = 64 << 10
	summaryShown   = 120
)

func SpoolDir(data string) string { return filepath.Join(data, "spool") }

// docs/implementation-rules/pkg-client.md#spool-ownership-and-binding
func RejectedDir(data string) string { return filepath.Join(data, "rejected") }

// docs/operate.md#local-mode-no-server
type entry struct {
	V           int             `json:"v"`
	Kind        string          `json:"kind"`
	Key         string          `json:"key"`
	Destination string          `json:"destination"`
	CreatedAt   time.Time       `json:"created_at"`
	Attempts    int             `json:"attempts"`
	NotBefore   time.Time       `json:"not_before"`
	LastError   string          `json:"last_error"`
	RejectedAt  *time.Time      `json:"rejected_at,omitempty"`
	Status      int             `json:"status,omitempty"`
	Response    json.RawMessage `json:"response,omitempty"`
	Body        json.RawMessage `json:"body"`
}

func (c *Client) newEntry(kind, key string, body []byte, now time.Time) entry {
	return entry{V: 1, Kind: kind, Key: key, Destination: c.destination, CreatedAt: now.UTC(), NotBefore: now.UTC(), Body: body}
}

// docs/implementation-rules/pkg-client.md#raw-bytes-and-stdout
func (e entry) encode() ([]byte, error) {
	head := e
	head.Response, head.Body = nil, nil
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(struct {
		V           int        `json:"v"`
		Kind        string     `json:"kind"`
		Key         string     `json:"key"`
		Destination string     `json:"destination"`
		CreatedAt   time.Time  `json:"created_at"`
		Attempts    int        `json:"attempts"`
		NotBefore   time.Time  `json:"not_before"`
		LastError   string     `json:"last_error"`
		RejectedAt  *time.Time `json:"rejected_at,omitempty"`
		Status      int        `json:"status,omitempty"`
	}{head.V, head.Kind, head.Key, head.Destination, head.CreatedAt, head.Attempts, head.NotBefore, head.LastError, head.RejectedAt, head.Status}); err != nil {
		return nil, err
	}
	out := bytes.TrimSuffix(bytes.TrimSuffix(buf.Bytes(), []byte("\n")), []byte("}"))
	if len(e.Response) > 0 {
		out = append(out, `,"response":`...)
		out = append(out, e.Response...)
	}
	out = append(out, `,"body":`...)
	out = append(out, e.Body...)
	out = append(out, "}\n"...)

	return out, nil
}

// docs/implementation-rules/pkg-client.md#spool-ownership-and-binding
func decodeEntry(data []byte) (entry, error) {
	var e entry
	if err := json.Unmarshal(data, &e); err != nil {
		return entry{}, err
	}
	if e.V != 1 || strings.TrimSpace(e.Kind) == "" || strings.TrimSpace(e.Key) == "" || len(e.Body) == 0 || e.CreatedAt.IsZero() {
		return entry{}, errors.New("not a version 1 spool entry")
	}
	if strings.TrimSpace(e.Destination) == "" {
		return entry{}, errors.New("the spool entry names no destination")
	}

	return e, nil
}

func newEntryName(now time.Time) string {
	var b [4]byte
	_, _ = rand.Read(b[:])

	return entryPrefix + now.UTC().Format("20060102T150405.000000000Z") + "-" + hex.EncodeToString(b[:]) + entrySuffix
}

func (c *Client) ensureDir(dir string) error { return ensureDir(dir, c.stderr) }

func ensureDir(dir string, stderr io.Writer) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		fmt.Fprintf(stderr, "agentfeedback: warning: cannot make %s owner-only (%v); run chmod 700 %s\n", dir, err, dir)
	}

	return nil
}

// docs/implementation-rules/pkg-client.md#spool-ownership-and-binding
func (c *Client) writeAtomic(dir, name string, data []byte) error {
	if err := c.ensureDir(dir); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, tempPrefix+name+".*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)

		return err
	}
	_, werr := f.Write(data)
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		_ = os.Remove(tmp)

		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
		_ = os.Remove(tmp)

		return err
	}

	return nil
}

func (c *Client) writeEntry(dir, name string, e entry) error {
	data, err := e.encode()
	if err != nil {
		return err
	}

	return c.writeAtomic(dir, name, data)
}

func (c *Client) writeRejected(name string, e entry, res result, now time.Time) error {
	at := now.UTC()
	e.RejectedAt = &at
	e.Status = res.status
	resp := res.response
	if len(resp) > responseKeep {
		resp = resp[:responseKeep]
	}
	if len(bytes.TrimSpace(resp)) > 0 && json.Valid(resp) {
		e.Response = resp
	} else if len(resp) > 0 {
		s, err := json.Marshal(string(resp))
		if err != nil {
			return err
		}
		e.Response = s
	}

	return c.writeEntry(RejectedDir(c.dataDir), name, e)
}

type FlushReport struct {
	Flushed          int
	Duplicates       int
	Pending          int
	Rejected         int
	Mismatched       int
	Expired          int
	Deferred         int
	OtherDestination int
	Stopped          string
}

type candidate struct {
	name string
	base string
}

// docs/implementation-rules/pkg-client.md#local-destination
func (c *Client) Flush(ctx context.Context) FlushReport {
	var rep FlushReport
	now := c.now()
	spool := SpoolDir(c.dataDir)
	c.pruneTemps(spool, now)
	c.pruneTemps(RejectedDir(c.dataDir), now)
	c.pruneRejected(now)

	var due []candidate
	for _, cand := range c.candidates(spool, now) {
		path := filepath.Join(spool, cand.name)
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		e, err := decodeEntry(data)
		if err != nil {
			c.quarantine(cand.name, err)

			continue
		}
		if e.Destination != c.destination {
			rep.OtherDestination++
			fmt.Fprintf(c.stderr, "agentfeedback: spool entry %s is for %s, not %s; left in place; %s\n", cand.base, e.Destination, c.destination, flushHint(e.Destination))

			continue
		}
		if c.expire(path, e, now) {
			rep.Expired++

			continue
		}
		if e.NotBefore.After(now) {
			rep.Deferred++

			continue
		}
		due = append(due, cand)
	}

	for _, cand := range due {
		if ctx.Err() != nil {
			rep.Stopped = "canceled"

			break
		}
		if stop := c.flushOne(ctx, cand, &rep); stop != "" {
			rep.Stopped = stop

			break
		}
	}

	return rep
}

func flushHint(dest string) string {
	if dest == LocalDestination {
		return "run agentfeedback flush --local"
	}

	return "run agentfeedback flush --server " + dest
}

// docs/implementation-rules/pkg-client.md#concurrent-flushes
func (c *Client) candidates(spool string, now time.Time) []candidate {
	entries, err := os.ReadDir(spool)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintf(c.stderr, "agentfeedback: warning: cannot read the spool %s (%v)\n", spool, err)
		}

		return nil
	}
	var out []candidate
	for _, de := range entries {
		name := de.Name()
		if !de.Type().IsRegular() || !strings.HasPrefix(name, entryPrefix) {
			continue
		}
		if strings.HasSuffix(name, entrySuffix) {
			out = append(out, candidate{name: name, base: name})

			continue
		}
		i := strings.Index(name, inflightMarker)
		if i < 0 {
			continue
		}
		ns, err := strconv.ParseInt(name[i+len(inflightMarker):], 10, 64)
		if err != nil || now.Sub(time.Unix(0, ns)) > inflightStale {
			out = append(out, candidate{name: name, base: name[:i] + entrySuffix})
		}
	}
	slices.SortFunc(out, func(a, b candidate) int { return strings.Compare(a.base, b.base) })

	return out
}

// docs/implementation-rules/pkg-client.md#concurrent-flushes
func (c *Client) quarantine(name string, why error) {
	c.Log(Outcome{Outcome: OutcomeError, Key: name, Reason: "quarantined"})
	from := filepath.Join(SpoolDir(c.dataDir), name)
	to := filepath.Join(RejectedDir(c.dataDir), name)
	if err := c.ensureDir(RejectedDir(c.dataDir)); err == nil {
		err = os.Rename(from, to)
		if err == nil {
			now := c.now()
			if err := os.Chtimes(to, now, now); err != nil {
				fmt.Fprintf(c.stderr, "agentfeedback: warning: cannot set the time of %s (%v); it may be pruned early\n", to, err)
			}
			fmt.Fprintf(c.stderr, "agentfeedback: warning: spool file %s is not a readable entry (%v); moved to %s and not retried\n", name, why, to)

			return
		}
	}
	fmt.Fprintf(c.stderr, "agentfeedback: warning: spool file %s is not a readable entry (%v) and could not be moved to %s\n", name, why, RejectedDir(c.dataDir))
}

// docs/operate.md#retention
func retention(e entry) time.Duration {
	if strings.EqualFold(strings.TrimSpace(e.Kind), "friction") && e.Destination != LocalDestination {
		return frictionMaxAge
	}

	return entryMaxAge
}

// docs/operate.md#retention
func (c *Client) expire(path string, e entry, now time.Time) bool {
	age := now.Sub(e.CreatedAt)
	friction := strings.EqualFold(strings.TrimSpace(e.Kind), "friction")
	if age <= retention(e) {
		return false
	}
	if err := os.Remove(path); err != nil {
		fmt.Fprintf(c.stderr, "agentfeedback: warning: cannot delete expired spool file %s (%v)\n", path, err)

		return false
	}
	note := ""
	if friction {
		var s struct {
			Summary string `json:"summary"`
		}
		if json.Unmarshal(e.Body, &s) == nil && s.Summary != "" {
			sum := s.Summary
			if len(sum) > summaryShown {
				sum = strings.ToValidUTF8(sum[:summaryShown], "")
			}
			note = fmt.Sprintf(" (summary: %q)", sum)
		}
	}
	fmt.Fprintf(c.stderr, "agentfeedback: warning: dropped spooled %s %s after %s unsent%s\n", e.Kind, e.Key, age.Round(time.Minute), note)
	c.Log(Outcome{Outcome: OutcomeError, Kind: e.Kind, Key: e.Key, Reason: "expired"})

	return true
}

// docs/implementation-rules/pkg-client.md#spool-ownership-and-binding
func (c *Client) pruneTemps(dir string, now time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, de := range entries {
		if !de.Type().IsRegular() || !strings.HasPrefix(de.Name(), tempPrefix) {
			continue
		}
		info, err := de.Info()
		if err != nil || now.Sub(info.ModTime()) <= tempMaxAge {
			continue
		}
		path := filepath.Join(dir, de.Name())
		if err := os.Remove(path); err != nil {
			fmt.Fprintf(c.stderr, "agentfeedback: warning: cannot delete stale temporary file %s (%v)\n", path, err)

			continue
		}
		fmt.Fprintf(c.stderr, "agentfeedback: warning: deleted stale temporary file %s\n", path)
	}
}

// docs/implementation-rules/pkg-client.md#concurrent-flushes
func (c *Client) pruneRejected(now time.Time) {
	dir := RejectedDir(c.dataDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, de := range entries {
		name := de.Name()
		if !de.Type().IsRegular() || !strings.HasPrefix(name, entryPrefix) {
			continue
		}
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var r struct {
			Kind       string `json:"kind"`
			Key        string `json:"key"`
			RejectedAt string `json:"rejected_at"`
		}
		_ = json.Unmarshal(data, &r)
		at, err := time.Parse(time.RFC3339Nano, r.RejectedAt)
		if err != nil {
			info, ierr := de.Info()
			if ierr != nil {
				continue
			}
			at = info.ModTime()
		}
		if now.Sub(at) <= rejectedMaxAge {
			continue
		}
		if err := os.Remove(path); err != nil {
			fmt.Fprintf(c.stderr, "agentfeedback: warning: cannot delete old rejected file %s (%v)\n", path, err)

			continue
		}
		fmt.Fprintf(c.stderr, "agentfeedback: warning: deleted rejected file %s (%s %s) after 30 days\n", path, r.Kind, r.Key)
		c.Log(Outcome{Outcome: OutcomeError, Kind: r.Kind, Key: r.Key, Reason: "rejected_expired"})
	}
}

// docs/implementation-rules/pkg-client.md#concurrent-flushes
func (c *Client) flushOne(ctx context.Context, cand candidate, rep *FlushReport) string {
	spool := SpoolDir(c.dataDir)
	claimed := filepath.Join(spool, cand.base[:len(cand.base)-len(entrySuffix)]+inflightMarker+strconv.FormatInt(c.now().UnixNano(), 10))
	if err := os.Rename(filepath.Join(spool, cand.name), claimed); err != nil {
		return ""
	}
	data, err := os.ReadFile(claimed)
	if err != nil {
		return ""
	}
	e, err := decodeEntry(data)
	if err != nil {
		c.quarantine(filepath.Base(claimed), err)

		return ""
	}
	if other, later := e.Destination != c.destination, e.NotBefore.After(c.now()); other || later {
		if err := os.Rename(claimed, filepath.Join(spool, cand.base)); err != nil {
			fmt.Fprintf(c.stderr, "agentfeedback: warning: cannot release %s (%v); it is retried once the claim is stale\n", claimed, err)
		}
		if other {
			rep.OtherDestination++
		} else {
			rep.Deferred++
		}

		return ""
	}

	res := c.send(ctx, e.Body, e.Kind, e.Key)
	now := c.now()
	e.Attempts++
	sid := SessionIDOf(e.Body)
	switch res.action {
	case actAccept:
		if err := os.Remove(claimed); err != nil {
			fmt.Fprintf(c.stderr, "agentfeedback: warning: cannot delete the delivered spool file %s (%v); it may be sent again, which the key makes harmless\n", claimed, err)
		}
		rep.Flushed++
		if res.duplicate {
			rep.Duplicates++
		}
		c.Log(Outcome{Outcome: OutcomeFlushed, Kind: e.Kind, Key: e.Key, ID: res.id, RequestID: res.requestID, SessionID: sid})

		return ""
	case actRetry, actHold:
		e.LastError = res.reason
		e.NotBefore = c.nextAttempt(now, e.Attempts, res)
		if err := c.writeEntry(spool, cand.base, e); err != nil {
			fmt.Fprintf(c.stderr, "agentfeedback: warning: cannot reschedule %s in %s (%v)\n", cand.base, spool, err)
		} else {
			_ = os.Remove(claimed)
		}
		rep.Pending++
		c.Log(Outcome{Outcome: OutcomeSpooled, Kind: e.Kind, Key: e.Key, RequestID: res.requestID, Reason: res.reason, SessionID: sid})
		if res.transport || res.action == actHold || c.local {
			return res.reason
		}

		return ""
	}

	o := Outcome{Outcome: OutcomeRejected, Kind: e.Kind, Key: e.Key, RequestID: res.requestID, Reason: res.reason, SessionID: sid}
	if res.action == actMismatch {
		o.Outcome = OutcomeMismatch
		rep.Mismatched++
	} else {
		rep.Rejected++
	}
	e.LastError = res.reason
	if err := c.writeRejected(cand.base, e, res, now); err != nil {
		o.Reason = "rejected_unwritable"
		c.echoBody(fmt.Sprintf("the rejected directory %s is not writable (%v)", RejectedDir(c.dataDir), err), e.Body)
		c.Log(o)

		return ""
	}
	_ = os.Remove(claimed)
	c.Log(o)

	return ""
}

func HasEntries(data string) bool {
	c := &Client{dataDir: data, stderr: io.Discard, now: time.Now}

	return len(c.candidates(SpoolDir(data), c.now())) > 0
}

// docs/implementation-rules/pkg-client.md#spool-ownership-and-binding
func HasDue(data string, now time.Time) bool { return hasDue(data, "", now) }

func HasDueFor(data, dest string, now time.Time) bool { return hasDue(data, dest, now) }

func hasDue(data, dest string, now time.Time) bool {
	c := &Client{dataDir: data, stderr: io.Discard, now: func() time.Time { return now }}
	spool := SpoolDir(data)
	for _, cand := range c.candidates(spool, now) {
		data, err := os.ReadFile(filepath.Join(spool, cand.name))
		if err != nil {
			continue
		}
		e, err := decodeEntry(data)
		if err != nil {
			return true
		}
		if now.Sub(e.CreatedAt) > retention(e) {
			if dest != "" && e.Destination == dest {
				return true
			}

			continue
		}
		if !e.NotBefore.After(now) {
			return true
		}
	}

	return false
}
