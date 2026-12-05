package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/agentfeedback/agentfeedback/v4/internal/store"
	"github.com/agentfeedback/agentfeedback/v4/pkg/envelope"
	"github.com/agentfeedback/agentfeedback/v4/pkg/schema"
)

type Conflict struct {
	Line       int    `json:"line"`
	UID        string `json:"uid"`
	ExistingID int64  `json:"existing_id"`
	Reason     string `json:"reason"`
}

type ImportWarning struct {
	Line    int    `json:"line"`
	Code    string `json:"code"`
	Pointer string `json:"pointer"`
	Message string `json:"message"`
}

type ImportResult struct {
	Imported  int             `json:"imported"`
	Skipped   int             `json:"skipped"`
	Conflicts []Conflict      `json:"conflicts"`
	Warnings  []ImportWarning `json:"warnings"`
	FirstID   *int64          `json:"first_id,omitempty"`
	LastID    *int64          `json:"last_id,omitempty"`
}

type importRecord struct {
	line     int
	sub      store.Submission
	warnings []schema.Detail
}

var recordMembers = map[string]bool{
	"id": true, "uid": true, "kind": true, "schema_version": true, "key": false, "summary": false,
	"machine": false, "model": false, "harness": false, "project": false, "occurred_at": false,
	"context": false, "payload": true, "content_hash": true, "created_at": true, "processed_at": false,
	"verdict": false, "resolution": false, "ref": false, "processed_by": false, "redacted_at": false,
}

var requiredRecordMembers = []string{"id", "uid", "kind", "schema_version", "payload", "content_hash", "created_at"}

var envelopeMembers = []string{
	"kind", "schema_version", "key", "summary", "machine", "model", "harness",
	"project", "occurred_at", "context", "payload",
}

var uuidForm = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[1-8][0-9a-fA-F]{3}-[89abAB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}$`)

func ValidUID(s string) bool { return uuidForm.MatchString(s) }

func (s *Service) Import(ctx context.Context, body []byte) (ImportResult, error) {
	if len(body) > ImportLimit {
		return ImportResult{}, &Problem{
			Status: 413, Code: CodeRequestTooLarge,
			Message: fmt.Sprintf("import body over %d bytes", ImportLimit),
		}
	}
	recs, err := verifyImport(body)
	if err != nil {
		return ImportResult{}, err
	}
	res := ImportResult{Conflicts: []Conflict{}, Warnings: []ImportWarning{}}
	err = s.write(ctx, func(q store.Querier) error {
		for _, r := range recs {
			_, err := store.GetByUID(ctx, q, r.sub.UID)
			if err == nil {
				res.Skipped++
				continue
			}
			if !errors.Is(err, store.ErrNotFound) {
				return err
			}
			if r.sub.Key != "" {
				existing, err := store.GetByKey(ctx, q, r.sub.Kind, r.sub.Key)
				if err == nil {
					res.Skipped++
					if existing.ContentHash != r.sub.ContentHash {
						res.Conflicts = append(res.Conflicts, Conflict{
							Line: r.line, UID: r.sub.UID,
							ExistingID: existing.ID, Reason: "key_mismatch",
						})
					}
					continue
				}
				if !errors.Is(err, store.ErrNotFound) {
					return err
				}
			}
			id, err := store.Insert(ctx, q, r.sub)
			if err != nil {
				return err
			}
			res.Imported++
			if res.FirstID == nil {
				first := id
				res.FirstID = &first
			}
			last := id
			res.LastID = &last
			for _, w := range r.warnings {
				res.Warnings = append(res.Warnings, ImportWarning{Line: r.line, Code: w.Code, Pointer: w.Pointer, Message: w.Message})
			}
		}
		return nil
	})
	if err != nil {
		return ImportResult{}, err
	}
	return capImportWarnings(res), nil
}

var errDryRun = errors.New("dry run")

// docs/operate.md#restore-and-migration
func (s *Service) Restore(ctx context.Context, body []byte, dryRun bool) (ImportResult, error) {
	recs, err := verifyRestore(body)
	if err != nil {
		return ImportResult{}, err
	}
	res := ImportResult{Conflicts: []Conflict{}, Warnings: []ImportWarning{}}
	err = s.write(ctx, func(q store.Querier) error {
		var maxID int64
		for _, r := range recs {
			maxID = max(maxID, r.sub.ID)
			_, err := store.GetByUID(ctx, q, r.sub.UID)
			if err == nil {
				res.Skipped++
				continue
			}
			if !errors.Is(err, store.ErrNotFound) {
				return err
			}
			_, err = store.GetByID(ctx, q, r.sub.ID)
			if err == nil {
				res.Skipped++
				res.Conflicts = append(res.Conflicts, Conflict{
					Line: r.line, UID: r.sub.UID,
					ExistingID: r.sub.ID, Reason: "id_taken",
				})
				continue
			}
			if !errors.Is(err, store.ErrNotFound) {
				return err
			}
			if r.sub.Key != "" {
				existing, err := store.GetByKey(ctx, q, r.sub.Kind, r.sub.Key)
				if err == nil {
					res.Skipped++
					if existing.ContentHash != r.sub.ContentHash {
						res.Conflicts = append(res.Conflicts, Conflict{
							Line: r.line, UID: r.sub.UID,
							ExistingID: existing.ID, Reason: "key_mismatch",
						})
					}
					continue
				}
				if !errors.Is(err, store.ErrNotFound) {
					return err
				}
			}
			if err := store.InsertWithID(ctx, q, r.sub); err != nil {
				return err
			}
			res.Imported++
			if res.FirstID == nil {
				first := r.sub.ID
				res.FirstID = &first
			}
			last := r.sub.ID
			res.LastID = &last
			for _, w := range r.warnings {
				res.Warnings = append(res.Warnings, ImportWarning{Line: r.line, Code: w.Code, Pointer: w.Pointer, Message: w.Message})
			}
		}
		if maxID > 0 {
			if err := store.SetSequence(ctx, q, maxID); err != nil {
				return err
			}
		}
		if dryRun {
			return errDryRun
		}
		return nil
	})
	if err != nil && !(dryRun && errors.Is(err, errDryRun)) {
		return ImportResult{}, err
	}
	return capImportWarnings(res), nil
}

func VerifyRestore(body []byte) error {
	_, err := verifyRestore(body)
	return err
}

func verifyRestore(body []byte) ([]importRecord, error) {
	recs, err := verifyImport(body)
	if err != nil {
		return nil, err
	}
	for _, r := range recs {
		if r.sub.ID == math.MaxInt64 {
			return nil, lineProblem(r.line, "invalid_value", "/id",
				"restore cannot preserve id %d: SQLite cannot allocate a subsequent ID", r.sub.ID)
		}
	}
	return recs, nil
}

func lineProblem(line int, code, pointer, format string, args ...any) *Problem {
	return invalid(code, pointer, "line %d: %s", line, fmt.Sprintf(format, args...))
}

func verifyImport(body []byte) ([]importRecord, error) {
	lines := bytes.Split(body, []byte("\n"))
	if n := len(lines); n > 0 && len(lines[n-1]) == 0 {
		lines = lines[:n-1]
	}
	for i, l := range lines {
		if len(l) == 0 {
			return nil, lineProblem(i+1, "invalid_format", "", "blank line; every line must be one JSON object")
		}
		if l[len(l)-1] == '\r' {
			return nil, lineProblem(i+1, "invalid_format", "", "line ends in CR; lines must end in LF alone")
		}
	}
	if len(lines) < 2 {
		return nil, invalid("invalid_format", "", "import must hold a header line and a trailer line, got %d lines", len(lines))
	}

	header, err := readObject(lines[0])
	if err != nil {
		return nil, lineProblem(1, "invalid_format", "", "header is not a JSON object: %v", err)
	}
	if raw, ok := find(header, "export_format"); !ok || string(raw) != "2" {
		return nil, lineProblem(1, "invalid_format", "/export_format", "export_format must be 2")
	}

	last := len(lines)
	trailer, err := readObject(lines[last-1])
	if err != nil {
		return nil, lineProblem(last, "invalid_format", "", "trailer is not a JSON object: %v", err)
	}
	if raw, ok := find(trailer, "export_complete"); !ok || string(raw) != "true" {
		return nil, lineProblem(last, "invalid_format", "/export_complete",
			"the last line must be the trailer with export_complete true; the export is incomplete")
	}
	records := lines[1 : last-1]
	rawCount, _ := find(trailer, "count")
	count, err := strconv.ParseInt(string(rawCount), 10, 64)
	if err != nil || count != int64(len(records)) {
		return nil, lineProblem(last, "invalid_value", "/count", "trailer count %s does not match the %d record lines",
			short(string(rawCount)), len(records))
	}
	digest := sha256.New()
	for _, l := range records {
		digest.Write(l)
		digest.Write([]byte{'\n'})
	}
	rawSum, _ := find(trailer, "sha256")
	var sum string
	if err := json.Unmarshal(rawSum, &sum); err != nil {
		return nil, lineProblem(last, "invalid_value", "/sha256", "trailer sha256 must be a string, got %s", short(string(rawSum)))
	}
	if sum != hex.EncodeToString(digest.Sum(nil)) {
		return nil, lineProblem(last, "invalid_value", "/sha256", "trailer sha256 %s does not match the record lines", short(sum))
	}

	out := make([]importRecord, 0, len(records))
	for i, l := range records {
		r, err := verifyRecord(i+2, l)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func find(members []member, name string) (json.RawMessage, bool) {
	for _, m := range members {
		if m.name == name {
			return m.raw, true
		}
	}
	return nil, false
}

func verifyRecord(line int, raw []byte) (importRecord, error) {
	members, err := readObject(raw)
	if err != nil {
		var dup *duplicateError
		if errors.As(err, &dup) {
			return importRecord{}, lineProblem(line, "duplicate_key", "/"+schema.EscapeToken(dup.name), "member %s appears more than once", short(dup.name))
		}
		return importRecord{}, lineProblem(line, "invalid_format", "", "record is not one JSON object: %v", err)
	}
	byName := map[string]json.RawMessage{}
	for _, m := range members {
		if _, ok := recordMembers[m.name]; !ok {
			return importRecord{}, lineProblem(line, "unknown_field", "/"+schema.EscapeToken(m.name), "member %s is not a record member", short(m.name))
		}
		byName[m.name] = m.raw
	}
	for _, name := range requiredRecordMembers {
		if _, ok := byName[name]; !ok {
			return importRecord{}, lineProblem(line, "required", "/"+name, "%s is required", name)
		}
	}
	str := func(name string) (string, bool, error) {
		raw, ok := byName[name]
		if !ok {
			return "", false, nil
		}
		var v string
		if jsonType(raw) != "a string" || json.Unmarshal(raw, &v) != nil {
			return "", false, lineProblem(line, "type_mismatch", "/"+name, "%s must be a string, got %s", name, jsonType(raw))
		}
		return v, true, nil
	}
	timestamp := func(name string) (*int64, error) {
		v, ok, err := str(name)
		if err != nil || !ok {
			return nil, err
		}
		micros, ok := parseStoredTime(v)
		if !ok {
			return nil, lineProblem(line, "invalid_format", "/"+name, "%s must be an RFC 3339 date-time, got %s", name, short(v))
		}
		return &micros, nil
	}

	rawID := byName["id"]
	id, idErr := strconv.ParseInt(string(rawID), 10, 64)
	if !plainInteger.Match(rawID) || idErr != nil {
		return importRecord{}, lineProblem(line, "type_mismatch", "/id", "id must be a positive integer, got %s", short(string(rawID)))
	}
	var sub store.Submission
	uid, _, err := str("uid")
	if err != nil {
		return importRecord{}, err
	}
	if !uuidForm.MatchString(uid) {
		return importRecord{}, lineProblem(line, "invalid_format", "/uid", "uid must be an RFC 9562 UUID in 8-4-4-4-12 hex form (version 1-8, variant 8, 9, a or b), got %s", short(uid))
	}
	hash, _, err := str("content_hash")
	if err != nil {
		return importRecord{}, err
	}
	if !hexHash.MatchString(hash) {
		return importRecord{}, lineProblem(line, "invalid_format", "/content_hash", "content_hash must be 64 lower-case hex digits, got %s", short(hash))
	}
	kind, _, err := str("kind")
	if err != nil {
		return importRecord{}, err
	}
	created, err := timestamp("created_at")
	if err != nil {
		return importRecord{}, err
	}
	for _, name := range []string{"occurred_at", "processed_at", "redacted_at"} {
		if _, err := timestamp(name); err != nil {
			return importRecord{}, err
		}
	}
	processedAt, _ := timestamp("processed_at")
	redactedAt, _ := timestamp("redacted_at")
	processing := map[string]*string{}
	for _, name := range []string{"verdict", "resolution", "ref", "processed_by"} {
		v, ok, err := str(name)
		if err != nil {
			return importRecord{}, err
		}
		if ok && processedAt == nil {
			return importRecord{}, lineProblem(line, "invalid_value", "/"+name, "%s is present but processed_at is not", name)
		}
		processing[name] = &v
	}

	tombstone := redactedAt != nil
	if tombstone {
		var compact bytes.Buffer
		if err := json.Compact(&compact, byName["payload"]); err != nil || compact.String() != store.Tombstone {
			return importRecord{}, lineProblem(line, "invalid_value", "/payload", "a redacted record's payload must be %s", store.Tombstone)
		}
		for _, name := range []string{"summary", "context"} {
			if _, ok := byName[name]; ok {
				return importRecord{}, lineProblem(line, "invalid_value", "/"+name, "a redacted record has no %s", name)
			}
		}
	}

	// docs/implementation-rules/internal-core.md#import
	var b strings.Builder
	b.WriteByte('{')
	for _, name := range envelopeMembers {
		v, ok := byName[name]
		if !ok || (name == "kind" && kind == store.KindUnknown) {
			continue
		}
		if b.Len() > 1 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Quote(name))
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	env, warnings, err := envelope.DecodeWithLimits([]byte(b.String()), ImportLimit, ImportDepth)
	if err != nil {
		var r *envelope.Rejection
		if errors.As(err, &r) {
			return importRecord{}, lineProblem(line, "invalid_format", "", "record envelope refused: %s", r.Message)
		}
		return importRecord{}, err
	}
	if tombstone {
		warnings = nil
	} else if got := env.ContentHash(); got != hash {
		return importRecord{}, lineProblem(line, "invalid_value", "/content_hash",
			"content_hash %s does not match the recomputed %s", hash, got)
	}
	sub, err = submissionOf(env)
	if err != nil {
		return importRecord{}, err
	}
	sub.ID = id
	sub.UID = strings.ToLower(uid)
	sub.ContentHash = hash
	sub.CreatedAt = *created
	sub.ProcessedAt = processedAt
	sub.RedactedAt = redactedAt
	for name, v := range processing {
		switch name {
		case "verdict":
			sub.Verdict = *v
		case "resolution":
			sub.Resolution = *v
		case "ref":
			sub.Ref = *v
		case "processed_by":
			sub.ProcessedBy = *v
		}
	}
	return importRecord{line: line, sub: sub, warnings: warnings}, nil
}

func capImportWarnings(res ImportResult) ImportResult {
	total := 0
	for _, w := range res.Warnings {
		total += len(w.Code) + len(w.Pointer)
	}
	if len(res.Warnings) <= envelope.WarningsMax && total <= envelope.WarningsBytes {
		return res
	}
	budget := envelope.WarningsBytes - len(envelope.WarningsTruncated)
	kept, used := 0, 0
	for kept < len(res.Warnings) && kept < envelope.WarningsMax-1 && used+len(res.Warnings[kept].Code)+len(res.Warnings[kept].Pointer) <= budget {
		used += len(res.Warnings[kept].Code) + len(res.Warnings[kept].Pointer)
		kept++
	}
	withheld := len(res.Warnings) - kept
	first := res.Warnings[kept]
	out := make([]ImportWarning, 0, kept+1)
	out = append(out, res.Warnings[:kept]...)
	res.Warnings = append(out, ImportWarning{
		Line: first.Line, Code: envelope.WarningsTruncated, Pointer: "",
		Message: fmt.Sprintf("%d more warnings withheld; the first %d are listed in line order", withheld, kept),
	})
	return res
}
