package client

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

const logName = "client.jsonl"

var logMaxBytes int64 = 10 << 20

func LogPath(cache string) string { return filepath.Join(cache, "log", logName) }

// docs/implementation-rules/pkg-client.md#client-log
type logLine struct {
	TS        string `json:"ts"`
	Outcome   string `json:"outcome"`
	Kind      string `json:"kind,omitempty"`
	Key       string `json:"key,omitempty"`
	ID        int64  `json:"id,omitempty"`
	RequestID string `json:"request_id,omitempty"`
	Reason    string `json:"reason,omitempty"`
	SessionID string `json:"session_id,omitempty"`
}

const maxSessionID = 128

// docs/implementation-rules/pkg-client.md#client-log
func SessionIDOf(body []byte) string {
	var b struct {
		Context map[string]json.RawMessage `json:"context"`
	}
	if json.Unmarshal(body, &b) != nil {
		return ""
	}
	var id string
	if raw, ok := b.Context["session_id"]; !ok || json.Unmarshal(raw, &id) != nil || len(id) > maxSessionID {
		return ""
	}

	return id
}

func FiledDir(cache string) string { return filepath.Join(cache, "filed") }

func FiledMarkerPath(cache, sessionID string) string {
	sum := sha256.Sum256([]byte(sessionID))

	return filepath.Join(FiledDir(cache), hex.EncodeToString(sum[:])[:32])
}

// docs/implementation-rules/pkg-client.md#client-log
func MarkFiled(cache string, o Outcome) {
	if o.Kind != "friction" || o.SessionID == "" {
		return
	}
	switch o.Outcome {
	case OutcomeSubmitted, OutcomeDuplicate, OutcomeSpooled, OutcomeFlushed:
	default:
		return
	}
	if os.MkdirAll(FiledDir(cache), 0o700) != nil {
		return
	}
	path := FiledMarkerPath(cache, o.SessionID)
	if f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE, 0o600); err == nil {
		_ = f.Close()
		now := time.Now()
		_ = os.Chtimes(path, now, now)
	}
}

// docs/implementation-rules/pkg-client.md#client-log
func (c *Client) Log(o Outcome) {
	LogTo(c.cacheDir, o, c.now(), c.stderr)
}

func LogTo(cache string, o Outcome, now time.Time, stderr io.Writer) {
	if stderr == nil {
		stderr = io.Discard
	}
	if err := appendLog(cache, o, now, stderr); err != nil {
		fmt.Fprintf(stderr, "agentfeedback: warning: cannot write the client log %s (%v)\n", LogPath(cache), err)
	}
	MarkFiled(cache, o)
}

func appendLog(cache string, o Outcome, now time.Time, stderr io.Writer) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(logLine{
		TS:        now.UTC().Format(time.RFC3339Nano),
		Outcome:   o.Outcome,
		Kind:      o.Kind,
		Key:       o.Key,
		ID:        o.ID,
		RequestID: o.RequestID,
		Reason:    o.Reason,
		SessionID: o.SessionID,
	}); err != nil {
		return err
	}
	line := buf.Bytes()

	path := LogPath(cache)
	if err := ensureDir(filepath.Dir(path), stderr); err != nil {
		return err
	}
	f, err := openLog(path)
	if err != nil {
		return err
	}
	if f, err = rotateIfFull(f, path, int64(len(line))); err != nil {
		return err
	}
	_, werr := f.Write(line)

	return errors.Join(werr, f.Close())
}

func openLog(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()

		return nil, err
	}

	return f, nil
}

// docs/implementation-rules/pkg-client.md#client-log
func rotateIfFull(f *os.File, path string, n int64) (*os.File, error) {
	fdInfo, err := f.Stat()
	if err != nil {
		_ = f.Close()

		return nil, err
	}
	if fdInfo.Size()+n <= logMaxBytes {
		return f, nil
	}
	if pathInfo, err := os.Stat(path); err == nil && os.SameFile(pathInfo, fdInfo) {
		if err := os.Rename(path, path+".1"); err != nil {
			_ = f.Close()

			return nil, err
		}
	}
	_ = f.Close()

	return openLog(path)
}
