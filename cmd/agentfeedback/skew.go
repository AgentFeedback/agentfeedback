package main

import (
	"errors"
	"io"

	"github.com/agentfeedback/agentfeedback/v4/internal/store"
	"github.com/agentfeedback/agentfeedback/v4/pkg/client"
)

// docs/implementation-rules/cmd-agentfeedback.md#schema-skew
const schemaTooNewReason = "schema_too_new: "

// docs/implementation-rules/cmd-agentfeedback.md#schema-skew
func logSchemaTooNew(cache string, err error) bool {
	if !errors.Is(err, store.ErrSchemaTooNew) {
		return false
	}
	client.LogTo(cache, client.Outcome{Outcome: client.OutcomeError, Reason: schemaTooNewReason + oneLine(err.Error())}, nowFunc(), io.Discard)

	return true
}
