package client

import (
	"bytes"
	"encoding/json"
	"io"
)

const (
	OutcomeSubmitted = "submitted"
	OutcomeDuplicate = "duplicate"
	OutcomeSpooled   = "spooled"
	OutcomeMismatch  = "mismatch"
	OutcomeRejected  = "rejected"
	OutcomeValid     = "valid"
	OutcomeError     = "error"
	OutcomeFlushed   = "flushed"
	OutcomeDisabled  = "disabled"
)

// docs/implementation-rules/pkg-client.md#raw-bytes-and-stdout
type Outcome struct {
	Outcome   string    `json:"outcome"`
	Kind      string    `json:"kind,omitempty"`
	Key       string    `json:"key,omitempty"`
	ID        int64     `json:"id,omitempty"`
	RequestID string    `json:"request_id,omitempty"`
	Reason    string    `json:"reason,omitempty"`
	Message   string    `json:"message,omitempty"`
	Warnings  []Warning `json:"warnings,omitempty"`
	SessionID string    `json:"-"`
}

type Warning struct {
	Code    string `json:"code"`
	Pointer string `json:"pointer"`
	Message string `json:"message"`
}

func (o Outcome) ExitCode() int {
	switch o.Outcome {
	case OutcomeSubmitted, OutcomeDuplicate, OutcomeSpooled, OutcomeValid, OutcomeDisabled, OutcomeFlushed:
		return 0
	}

	return 1
}

func (o Outcome) Write(w io.Writer) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(o); err != nil {
		return err
	}
	_, err := w.Write(buf.Bytes())

	return err
}

func Valid(kind, key string) Outcome {
	return Outcome{Outcome: OutcomeValid, Kind: kind, Key: key}
}

func Disabled(reason string) Outcome {
	return Outcome{Outcome: OutcomeDisabled, Reason: reason}
}
