package core

import (
	"context"
	"errors"
	"fmt"

	"github.com/agentfeedback/agentfeedback/v4/internal/store"
	"github.com/agentfeedback/agentfeedback/v4/pkg/canonjson"
	"github.com/agentfeedback/agentfeedback/v4/pkg/envelope"
	"github.com/agentfeedback/agentfeedback/v4/pkg/schema"
	"github.com/agentfeedback/agentfeedback/v4/pkg/scrub"
)

type CreateResult struct {
	Record   Record
	Warnings []schema.Detail
	Created  bool
	Scrubbed scrub.Counts `json:"-"`
}

func (c CreateResult) MarshalJSON() ([]byte, error) {
	warnings := c.Warnings
	if warnings == nil {
		warnings = []schema.Detail{}
	}
	return Marshal(struct {
		Submission Record          `json:"submission"`
		Warnings   []schema.Detail `json:"warnings"`
	}{c.Record, warnings})
}

func (s *Service) Create(ctx context.Context, body []byte) (CreateResult, error) {
	var scrubbed scrub.Counts
	if s.config.ScrubIngest {
		// docs/operate.md#configuration
		if out, c, err := scrub.JSON(body); err == nil {
			body, scrubbed = out, c
		}
	}
	env, warnings, err := envelope.Decode(body)
	if err != nil {
		var r *envelope.Rejection
		if errors.As(err, &r) {
			return CreateResult{}, &Problem{Status: r.Status, Code: r.Code, Message: r.Message}
		}
		return CreateResult{}, err
	}
	sub, err := submissionOf(env)
	if err != nil {
		return CreateResult{}, err
	}
	sub.ContentHash = env.ContentHash()

	result := CreateResult{Warnings: warnings, Scrubbed: scrubbed}
	err = s.write(ctx, func(q store.Querier) error {
		// docs/implementation-rules/internal-core.md#create
		now := s.nowMicros()
		var existing store.Submission
		var err error
		if sub.Key != "" {
			existing, err = store.GetByKey(ctx, q, sub.Kind, sub.Key)
			if err == nil && existing.ContentHash != sub.ContentHash {
				msg := fmt.Sprintf("key %q already names submission %d with different content", sub.Key, existing.ID)
				return &Problem{
					Status: 409, Code: CodeReplayMismatch,
					Message: fmt.Sprintf("key %q was already used with different content", sub.Key),
					Details: []Detail{{Code: "key_reused", Pointer: "/key", Message: msg, ExistingID: existing.ID}},
				}
			}
		} else {
			existing, err = store.GetRecentByHash(ctx, q, sub.ContentHash, now-DedupeWindow.Microseconds(), now)
		}
		switch {
		case err == nil:
			result.Record = Record{existing}
			return nil
		case !errors.Is(err, store.ErrNotFound):
			return err
		}
		if sub.UID, err = s.newUID(); err != nil {
			return err
		}
		sub.CreatedAt = now
		id, err := store.Insert(ctx, q, sub)
		if store.IsUniqueViolation(err) {
			return fmt.Errorf("insert after identity lookups: %w", err)
		}
		if err != nil {
			return err
		}
		sub.ID = id
		result.Record = Record{sub}
		result.Created = true
		return nil
	})
	if err != nil {
		return CreateResult{}, err
	}
	return result, nil
}

func submissionOf(env *envelope.Envelope) (store.Submission, error) {
	tree := env.Tree()
	sub := store.Submission{
		Kind:          env.Kind,
		SchemaVersion: int64(env.SchemaVersion),
		Key:           env.Key,
		Summary:       env.Summary,
		Machine:       env.Machine,
		Model:         env.Model,
		Harness:       env.Harness,
		Project:       env.Project,
		Payload:       canonjson.Marshal(env.Payload),
	}
	if c, ok := tree["context"]; ok {
		sub.Context = canonjson.Marshal(c)
	}
	if env.OccurredAt != "" {
		micros, ok := parseStoredTime(env.OccurredAt)
		if !ok {
			return store.Submission{}, fmt.Errorf("decoder produced an unparseable occurred_at %q", env.OccurredAt)
		}
		sub.OccurredAt = &micros
	}
	return sub, nil
}
