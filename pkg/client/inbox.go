package client

import (
	"context"
	"io"
	"path/filepath"
)

func InboxDir(data string) string { return filepath.Join(data, "inbox") }

type Delivery struct {
	Outcome Outcome
	Retry   bool
	Hold    bool
	// docs/implementation-rules/pkg-client.md#inbox-delivery
	Problem []byte
}

// docs/implementation-rules/pkg-client.md#inbox-delivery
func (c *Client) Deliver(ctx context.Context, body []byte) Delivery {
	prepared, kind, key, err := PrepareBody(body)
	if err != nil {
		return Delivery{Outcome: Outcome{Outcome: OutcomeRejected, Reason: "invalid_body", Message: err.Error()}}
	}
	quiet := *c
	quiet.stderr = io.Discard
	res := quiet.send(ctx, prepared, kind, key)
	d := Delivery{Outcome: Outcome{Kind: kind, Key: key, RequestID: res.requestID, Reason: res.reason, Message: res.message, SessionID: SessionIDOf(prepared)}}
	switch res.action {
	case actAccept:
		d.Outcome.Outcome, d.Outcome.ID, d.Outcome.Reason = OutcomeSubmitted, res.id, ""
		if res.duplicate {
			d.Outcome.Outcome = OutcomeDuplicate
		}
	case actRetry:
		d.Outcome.Outcome, d.Retry = OutcomeError, true
	case actHold:
		d.Outcome.Outcome, d.Hold = OutcomeError, true
	case actMismatch:
		d.Outcome.Outcome, d.Problem = OutcomeMismatch, res.response
	case actReject:
		d.Outcome.Outcome, d.Problem = OutcomeRejected, res.response
	}
	if len(d.Problem) > responseKeep {
		d.Problem = d.Problem[:responseKeep]
	}

	return d
}
