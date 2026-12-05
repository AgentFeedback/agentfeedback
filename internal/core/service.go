// docs/implementation-rules/internal-core.md#package-boundary
package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/agentfeedback/agentfeedback/v4/internal/store"
	"github.com/agentfeedback/agentfeedback/v4/pkg/envelope"
)

const DedupeWindow = 24 * time.Hour

const (
	ImportLimit        = 33554432
	ImportDepth        = envelope.MaxDepth + envelope.StoredDepthHeadroom
	ListMax            = 500
	ListMaxWithPayload = 100
	ListDefault        = 50
	ProcessedIDsMax    = 500
	ExportMax          = 500
	QMaxBytes          = 200
	StatsTopMax        = 50
	StatsTopDefault    = 10
	VerdictBytes       = 64
	ResolutionBytes    = 2000
	RefBytes           = 200
	ProcessedByBytes   = 200
)

const (
	APIVersion   = "1.0"
	ExportFormat = 2
)

const (
	CodeBadRequest      = "bad_request"
	CodeValidation      = "validation_error"
	CodeNotFound        = "not_found"
	CodeReplayMismatch  = "replay_mismatch"
	CodeRequestTooLarge = "request_too_large"
	CodeUnavailable     = "unavailable"
)

var Features = []string{"q", "stats", "export.after_id", "export.limit", "import", "mcp", "redaction"}

type Config struct {
	Version     string
	Features    []string
	ScrubIngest bool
}

type Detail struct {
	Code       string `json:"code"`
	Pointer    string `json:"pointer"`
	Message    string `json:"message"`
	ExistingID int64  `json:"existing_id,omitempty"`
}

type Problem struct {
	Status  int
	Code    string
	Message string
	Details []Detail
}

func (p *Problem) Error() string { return p.Code + ": " + p.Message }

func invalid(code, pointer, format string, args ...any) *Problem {
	msg := fmt.Sprintf(format, args...)
	return &Problem{Status: 400, Code: CodeValidation, Message: msg,
		Details: []Detail{{Code: code, Pointer: pointer, Message: msg}}}
}

func notFound(id int64) *Problem {
	return &Problem{Status: 404, Code: CodeNotFound, Message: fmt.Sprintf("submission %d not found", id)}
}

type Service struct {
	db     *store.DB
	now    func() time.Time
	newUID func() (string, error)
	config Config
}

type Option func(*Service)

func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

func WithUIDGenerator(newUID func() (string, error)) Option {
	return func(s *Service) { s.newUID = newUID }
}

func New(db *store.DB, config Config, opts ...Option) *Service {
	s := &Service{db: db, now: time.Now, newUID: newUUIDv7, config: config}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func newUUIDv7() (string, error) {
	u, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("generate uid: %w", err)
	}
	return strings.ToLower(u.String()), nil
}

// docs/implementation-rules/internal-core.md#package-boundary
func storeErr(err error) error {
	if err == nil {
		return nil
	}
	var p *Problem
	if errors.As(err, &p) {
		return p
	}
	if store.IsBusy(err) {
		return &Problem{Status: 503, Code: CodeUnavailable, Message: "the database is busy; retry shortly"}
	}
	return err
}

func (s *Service) write(ctx context.Context, fn func(store.Querier) error) error {
	return storeErr(s.db.Write(ctx, fn))
}

func (s *Service) read(ctx context.Context, fn func(store.Querier) error) error {
	return storeErr(s.db.Read(ctx, fn))
}

func checkID(id int64) error {
	if id <= 0 {
		return invalid("out_of_range", "/id", "id must be a positive integer, got %d", id)
	}
	return nil
}

func (s *Service) nowMicros() int64 { return s.now().UnixMicro() }
