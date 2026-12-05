package core

import (
	"bytes"
	"encoding/json"
	"strconv"
	"time"

	"github.com/agentfeedback/agentfeedback/v4/internal/store"
	"github.com/agentfeedback/agentfeedback/v4/pkg/canonjson"
	"github.com/agentfeedback/agentfeedback/v4/pkg/schema"
)

// docs/implementation-rules/internal-core.md#record-encoding
type Record struct {
	store.Submission
}

func (r Record) MarshalJSON() ([]byte, error) { return r.AppendJSON(nil), nil }

func (r Record) AppendJSON(dst []byte) []byte {
	s := r.Submission
	w := objectWriter{dst: append(dst, '{')}
	w.int("id", s.ID)
	w.str("uid", s.UID)
	w.str("kind", s.Kind)
	w.int("schema_version", s.SchemaVersion)
	w.optStr("key", s.Key)
	w.optStr("summary", s.Summary)
	w.optStr("machine", s.Machine)
	w.optStr("model", s.Model)
	w.optStr("harness", s.Harness)
	w.optStr("project", s.Project)
	w.optTime("occurred_at", s.OccurredAt)
	w.raw("context", s.Context)
	w.raw("payload", s.Payload)
	w.str("content_hash", s.ContentHash)
	w.time("created_at", s.CreatedAt)
	w.optTime("processed_at", s.ProcessedAt)
	w.optTime("redacted_at", s.RedactedAt)
	w.optStr("verdict", s.Verdict)
	w.optStr("resolution", s.Resolution)
	w.optStr("ref", s.Ref)
	w.optStr("processed_by", s.ProcessedBy)
	return append(w.dst, '}')
}

type objectWriter struct {
	dst []byte
	n   int
}

func (w *objectWriter) name(name string) {
	if w.n > 0 {
		w.dst = append(w.dst, ',')
	}
	w.n++
	w.dst = canonjson.AppendString(w.dst, name)
	w.dst = append(w.dst, ':')
}

func (w *objectWriter) int(name string, v int64) {
	w.name(name)
	w.dst = strconv.AppendInt(w.dst, v, 10)
}

func (w *objectWriter) str(name, v string) {
	w.name(name)
	w.dst = canonjson.AppendString(w.dst, v)
}

func (w *objectWriter) optStr(name, v string) {
	if v != "" {
		w.str(name, v)
	}
}

func (w *objectWriter) time(name string, micros int64) {
	w.str(name, formatMicros(micros))
}

func (w *objectWriter) optTime(name string, micros *int64) {
	if micros != nil {
		w.time(name, *micros)
	}
}

func (w *objectWriter) raw(name string, v json.RawMessage) {
	if v != nil {
		w.name(name)
		w.dst = append(w.dst, v...)
	}
}

func formatMicros(micros int64) string {
	return schema.FormatDateTime(time.UnixMicro(micros))
}

func parseStoredTime(text string) (int64, bool) {
	t, ok := schema.ParseDateTime(text)
	if !ok {
		return 0, false
	}
	return t.UnixMicro(), true
}

// docs/implementation-rules/internal-core.md#record-encoding
func Marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

func records(subs []store.Submission) []Record {
	out := make([]Record, len(subs))
	for i, s := range subs {
		out[i] = Record{s}
	}
	return out
}
