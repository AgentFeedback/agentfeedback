package envelope

import (
	"encoding/json"
	"strconv"

	"github.com/agentfeedback/agentfeedback/v4/pkg/canonjson"
)

const BodyLimit = 10485760

// docs/implementation-rules/pkg-envelope.md#rules-read-from-the-schema
const MaxDepth = 512

// docs/implementation-rules/pkg-envelope.md#import-re-decodes-stored-envelopes
const StoredDepthHeadroom = 2

type Envelope struct {
	Kind          string
	SchemaVersion uint64
	Key           string
	Summary       string
	Machine       string
	Model         string
	Harness       string
	Project       string
	OccurredAt    string
	Context       map[string]string
	Payload       map[string]any
}

// docs/implementation-rules/pkg-envelope.md#payload-sharing
func (e *Envelope) Tree() map[string]any {
	t := map[string]any{
		"kind":           e.Kind,
		"schema_version": json.Number(strconv.FormatUint(e.SchemaVersion, 10)),
		"payload":        e.Payload,
	}
	for name, value := range map[string]string{
		"key": e.Key, "summary": e.Summary, "machine": e.Machine, "model": e.Model,
		"harness": e.Harness, "project": e.Project, "occurred_at": e.OccurredAt,
	} {
		if value != "" {
			t[name] = value
		}
	}
	if e.Context != nil {
		context := make(map[string]any, len(e.Context))
		for k, v := range e.Context {
			context[k] = v
		}
		t["context"] = context
	}
	return t
}

var identityMembers = []string{"kind", "schema_version", "machine", "model", "harness", "project", "summary", "payload"}

// docs/implementation-rules/pkg-envelope.md#payload-sharing
func (e *Envelope) IdentityTree() map[string]any {
	tree := e.Tree()
	identity := make(map[string]any, len(identityMembers))
	for _, name := range identityMembers {
		if v, ok := tree[name]; ok {
			identity[name] = v
		}
	}
	return identity
}

func (e *Envelope) ContentHash() string {
	return canonjson.Sum(e.IdentityTree())
}

type Rejection struct {
	Status  int
	Code    string
	Message string
}

func (r *Rejection) Error() string { return r.Code + ": " + r.Message }
