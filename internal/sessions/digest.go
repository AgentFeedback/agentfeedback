package sessions

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/agentfeedback/agentfeedback/v4/internal/detect"
	"github.com/agentfeedback/agentfeedback/v4/internal/store"
	"github.com/agentfeedback/agentfeedback/v4/pkg/scrub"
)

const Notice = "This digest is shown to the model that reads it and so reaches that model's provider; agentfeedback itself stores and sends none of it."

const timeLayout = "2006-01-02T15:04:05.000Z"

var flagPhrases = []string{
	"doesn't work", "does not work", "still failing", "still broken", "wrong", "why did you",
	"that's not", "not what i", "broken", "again",
}

var flagRes = func() []*regexp.Regexp {
	out := make([]*regexp.Regexp, len(flagPhrases))
	for i, p := range flagPhrases {
		out[i] = regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(p) + `\b`)
	}

	return out
}()

var exitLine = regexp.MustCompile(`^Exit code (-?\d+)\s*$`)

type DigestRequest struct {
	Refs                []string
	Unprocessed         bool
	Harness             string
	Limit               int
	AllowUnknownProject bool
}

func digestSupported(r reader) bool {
	_, cursor := r.(cursorReader)
	return !cursor
}

const cursorDigestReason = "Cursor transcripts support storage capture only; semantic digest support is unverified"

type Event struct {
	Span       string `json:"span"`
	Ref        string `json:"ref"`
	At         string `json:"at,omitempty"`
	Type       string `json:"type"`
	Summary    string `json:"summary,omitempty"`
	Tool       string `json:"tool,omitempty"`
	ArgsDigest string `json:"args_digest,omitempty"`
	Status     string `json:"status,omitempty"`
	ExitCode   *int   `json:"exit_code,omitempty"`
	ErrorClass string `json:"error_class,omitempty"`
	Excerpt    string `json:"excerpt,omitempty"`
	Self       bool   `json:"self,omitempty"`
}

type Retry struct {
	Span       string `json:"span"`
	OfSpan     string `json:"of_span"`
	Tool       string `json:"tool"`
	ArgsDigest string `json:"args_digest"`
}

type Flag struct {
	Span   string `json:"span"`
	Phrase string `json:"phrase"`
}

type SessionDigest struct {
	Ref          string         `json:"ref"`
	Harness      string         `json:"harness"`
	SessionID    string         `json:"session_id"`
	Project      string         `json:"project"`
	Cwd          string         `json:"cwd"`
	Start        string         `json:"start,omitempty"`
	End          string         `json:"end,omitempty"`
	Model        string         `json:"model,omitempty"`
	FromOffset   int64          `json:"from_offset"`
	Truncated    bool           `json:"truncated"`
	Counts       Counts         `json:"counts"`
	Events       []Event        `json:"events"`
	Retries      []Retry        `json:"retries"`
	Denials      []string       `json:"denials"`
	Flagged      []Flag         `json:"flagged"`
	FinalExcerpt string         `json:"final_excerpt,omitempty"`
	SkillsUsed   []SessionSkill `json:"skills_used"`
}

type DigestError struct {
	Ref     string `json:"ref"`
	State   string `json:"state"`
	Message string `json:"message"`
}

type DigestOutput struct {
	Notice          string          `json:"notice"`
	DetectorVersion string          `json:"detector_version"`
	Sessions        []SessionDigest `json:"sessions"`
	Errors          []DigestError   `json:"errors"`
	Deferred        []string        `json:"deferred"`
}

type RefusedError struct {
	Ref    string
	State  string
	Reason string
}

func (e *RefusedError) Error() string {
	msg := e.Ref + ": session is " + e.State
	if e.Reason != "" {
		msg += " (" + e.Reason + ")"
	}

	return msg
}

var ErrSessionNotFound = errors.New("session not found")

var ErrSpanNotFound = errors.New("span not found in session")

func find(cands []candidate, sessionID string) (candidate, bool) {
	for _, c := range cands {
		if c.sessionID == sessionID {
			return c, true
		}
	}

	return candidate{}, false
}

type listing struct {
	cands    []candidate
	problems []problem
	err      error
}

func refusedStore(err error) string {
	switch {
	case err == nil || errors.Is(err, fs.ErrNotExist):
		return ""
	case errors.Is(err, errUnsupported):
		return StateUnsupportedFormat
	default:
		return StateUnreadable
	}
}

func Digest(ctx context.Context, db *store.DB, env Env, req DigestRequest) (DigestOutput, error) {
	out := DigestOutput{Notice: Notice, DetectorVersion: DetectorVersion, Sessions: []SessionDigest{}, Errors: []DigestError{}, Deferred: []string{}}

	var evs []*evaluated
	if req.Unprocessed {
		if len(req.Refs) > 0 {
			return DigestOutput{}, errors.New("digest: give refs or unprocessed, not both")
		}
		rs, err := selectReaders(req.Harness)
		if err != nil {
			return DigestOutput{}, err
		}
		for _, r := range rs {
			if !digestSupported(r) {
				if req.Harness != "" {
					cands, _, err := r.candidates(env)
					if err != nil && !errors.Is(err, fs.ErrNotExist) {
						return DigestOutput{}, err
					}
					for _, c := range cands {
						out.Errors = append(out.Errors, DigestError{Ref: Ref(r.harness(), c.sessionID), State: StateUnsupportedFormat, Message: cursorDigestReason})
					}
				}
				continue
			}
			_, all, _, err := evaluateAll(ctx, db, env, r, time.Time{})
			if err != nil {
				return DigestOutput{}, err
			}
			for _, ev := range all {
				if ev.state == StateNew || ev.state == StateChanged || (ev.state == StateUnknownProject && req.AllowUnknownProject) {
					evs = append(evs, ev)
				}
			}
		}
		sortEvaluated(evs)
		if req.Limit > 0 && len(evs) > req.Limit {
			evs = evs[:req.Limit]
		}
		for i, ev := range evs {
			if err := ctx.Err(); err != nil {
				return DigestOutput{}, err
			}
			evs[i] = read(env, ev.r, ev.c, ev.row, true)
		}
	} else {
		listed := map[string]listing{}
		for _, ref := range req.Refs {
			if err := ctx.Err(); err != nil {
				return DigestOutput{}, err
			}
			h, id, err := ParseRef(ref)
			if err != nil {
				return DigestOutput{}, err
			}
			var row *store.SessionSeen
			if err := db.Read(ctx, func(q store.Querier) error {
				s, ok, err := store.GetSession(ctx, q, h, id)
				if ok {
					row = &s
				}

				return err
			}); err != nil {
				return DigestOutput{}, err
			}
			ev, refused := readRef(env, listed, h, id, row)
			if refused != nil {
				out.Errors = append(out.Errors, *refused)

				continue
			}
			if ev.state == StateProcessed {
				ev.from = 0
			}
			evs = append(evs, ev)
		}
	}

	var marks []store.SessionDigest
	total := 0
	skills := newSkillIndex(env)
	now := env.now().UnixMicro()
	for _, ev := range evs {
		if err := ctx.Err(); err != nil {
			return DigestOutput{}, err
		}
		ref := Ref(ev.r.harness(), ev.c.sessionID)
		if refused := refusal(ev, req.AllowUnknownProject); refused != nil {
			out.Errors = append(out.Errors, *refused)

			continue
		}
		sd, size, covered, err := buildDigest(ev, skills)
		if err != nil {
			return DigestOutput{}, err
		}
		if total+size > MaxRunBytes {
			out.Deferred = append(out.Deferred, scrubString(ref))

			continue
		}
		total += size
		out.Sessions = append(out.Sessions, sd)
		marks = append(marks, store.SessionDigest{
			Harness: ev.r.harness(), SessionID: ev.c.sessionID, Path: ev.c.path,
			Mtime: ev.c.mtime.UnixNano(), Size: covered, Head: ev.tr.head, DigestedAt: now,
		})
	}
	scrubErrors(out.Errors)
	if len(marks) > 0 {
		if err := db.Write(ctx, func(q store.Querier) error {
			for _, m := range marks {
				if err := store.UpsertSessionDigest(ctx, q, m); err != nil {
					return err
				}
			}

			return nil
		}); err != nil {
			return DigestOutput{}, err
		}
	}

	return out, nil
}

func readRef(env Env, listed map[string]listing, h, id string, row *store.SessionSeen) (*evaluated, *DigestError) {
	ref := Ref(h, id)
	r, _ := readerFor(h)
	l, ok := listed[h]
	if !ok {
		l.cands, l.problems, l.err = r.candidates(env)
		listed[h] = l
	}
	if state := refusedStore(l.err); state != "" {
		return nil, &DigestError{Ref: ref, State: state, Message: (&RefusedError{Ref: ref, State: state, Reason: l.err.Error()}).Error()}
	}
	c, ok := find(l.cands, id)
	if !ok {
		state, msg := StateAbsent, "no session file carries this session id"
		if row != nil {
			msg = "the session file is gone"
			if st, reason := unlisted(l.problems, row.Path); st != StateAbsent {
				state, msg = st, reason
			}
		}

		return nil, &DigestError{Ref: ref, State: state, Message: msg}
	}

	return read(env, r, c, row, true), nil
}

func refusal(ev *evaluated, allowUnknown bool) *DigestError {
	ref := Ref(ev.r.harness(), ev.c.sessionID)
	if !digestSupported(ev.r) {
		return &DigestError{Ref: ref, State: StateUnsupportedFormat, Message: cursorDigestReason}
	}
	switch ev.state {
	case StateNew, StateChanged, StateProcessed:
	case StateUnknownProject:
		if allowUnknown {
			break
		}

		return &DigestError{Ref: ref, State: ev.state, Message: "the session records no working directory, so no project policy can be checked; allow unknown projects to digest it"}
	default:
		return &DigestError{Ref: ref, State: ev.state, Message: (&RefusedError{Ref: ref, State: ev.state, Reason: ev.reason}).Error()}
	}

	return nil
}

func scrubErrors(errs []DigestError) {
	for i := range errs {
		errs[i].Ref = scrubString(errs[i].Ref)
		errs[i].Message = scrubString(errs[i].Message)
	}
}

func sortEvaluated(evs []*evaluated) {
	slices.SortStableFunc(evs, func(a, b *evaluated) int {
		if c := a.lastSeen().Compare(b.lastSeen()); c != 0 {
			return c
		}

		return strings.Compare(Ref(a.r.harness(), a.c.sessionID), Ref(b.r.harness(), b.c.sessionID))
	})
}

type spanned[T any] struct {
	offset int64
	done   int64
	owner  int
	v      T
	size   int
}

func buildDigest(ev *evaluated, skills *skillIndex) (SessionDigest, int, int64, error) {
	tr := ev.tr
	ref := Ref(ev.r.harness(), ev.c.sessionID)
	sd := SessionDigest{
		Ref: ref, Harness: ev.r.harness(), SessionID: ev.c.sessionID, Model: tr.lastModel,
		FromOffset: ev.from, Counts: tr.counts(ev.from),
	}
	used := skills.matched(tr, ev.from)
	sd.SkillsUsed = skillsBefore(used, tr.size)
	if sd.SkillsUsed == nil {
		sd.SkillsUsed = []SessionSkill{}
	}
	if len(tr.cwds) > 0 {
		sd.Project, sd.Cwd = tr.cwds[0], tr.lastCwd
	}
	if !tr.start.IsZero() {
		sd.Start, sd.End = tr.start.Format(timeLayout), tr.end.Format(timeLayout)
	}

	var events []spanned[Event]
	var retries []spanned[Retry]
	var denials []spanned[string]
	var flagged []spanned[Flag]
	failed := map[string]int{}
	for _, e := range tr.entries {
		in := e.offset >= ev.from
		at := ""
		if !e.at.IsZero() {
			at = e.at.Format(timeLayout)
		}
		switch {
		case !in:
		case e.kind == kindPrompt:
			events = append(events, spanned[Event]{offset: e.offset, done: e.offset, v: Event{
				Span: e.span, Ref: ref + "#" + e.span, At: at, Type: "prompt", Summary: summary(e.text),
			}})
			for i, re := range flagRes {
				if re.MatchString(e.text) {
					flagged = append(flagged, spanned[Flag]{offset: e.offset, owner: len(events) - 1, v: Flag{Span: e.span, Phrase: flagPhrases[i]}})
				}
			}
		case e.kind == kindAssistantText:
			sd.FinalExcerpt = excerpt(e.text)
		case e.kind == kindToolCall:
			if e.text != "" {
				sd.FinalExcerpt = excerpt(e.text)
			}
		}
		for _, c := range e.calls {
			digest := argsDigest(c)
			key := c.tool + "\x00" + digest
			if of, ok := failed[key]; ok && in {
				retries = append(retries, spanned[Retry]{offset: e.offset, owner: of, v: Retry{Span: e.span, OfSpan: events[of].v.Span, Tool: c.tool, ArgsDigest: digest}})
			}
			if !c.result || c.status == statusOK || (!in && c.resultOffset < ev.from) {
				continue
			}
			failed[key] = len(events)
			ev := Event{
				Span: e.span, Ref: ref + "#" + e.span, At: at, Type: "tool_call", Tool: c.tool, ArgsDigest: digest,
				Status: c.status, Excerpt: excerpt(c.content),
				Self: (c.hasCommand && detect.IsSelf(c.command)) || strings.Contains(strings.ToLower(c.tool), "agentfeedback"),
			}
			switch c.status {
			case statusDenied:
				ev.ErrorClass = "denied"
				denials = append(denials, spanned[string]{offset: e.offset, done: c.resultOffset, owner: len(events), v: e.span})
			case statusInterrupted:
				ev.ErrorClass = "interrupted"
			default:
				ev.ErrorClass = "tool_error"
				if c.exitCode != nil {
					if *c.exitCode == 0 {
						break
					}
					n := *c.exitCode
					ev.ExitCode, ev.ErrorClass = &n, "exit"

					break
				}
				first, _, _ := strings.Cut(c.content, "\n")
				if m := exitLine.FindStringSubmatch(first); m != nil {
					if n, err := strconv.Atoi(m[1]); err == nil {
						ev.ExitCode, ev.ErrorClass = &n, "exit"
					}
				}
			}
			events = append(events, spanned[Event]{offset: e.offset, done: c.resultOffset, v: ev})
		}
	}

	if err := scrubItems(events, retries, denials, flagged); err != nil {
		return SessionDigest{}, 0, 0, err
	}
	head := sd
	head.Events, head.Retries, head.Denials, head.Flagged = []Event{}, []Retry{}, []string{}, []Flag{}
	if _, err := scrubbed(&head); err != nil {
		return SessionDigest{}, 0, 0, err
	}
	kept := make([]bool, len(events))
	assemble := func(truncated bool, covered int64) ([]byte, SessionDigest, error) {
		out := head
		if out.SkillsUsed = skillsBefore(used, covered); out.SkillsUsed == nil {
			out.SkillsUsed = []SessionSkill{}
		}
		out.Events = take(events, kept, true)
		out.Retries = take(retries, kept, false)
		out.Denials = take(denials, kept, false)
		out.Flagged = take(flagged, kept, false)
		out.Truncated = truncated
		b, err := json.Marshal(out)

		return b, out, err
	}
	for i := range kept {
		kept[i] = true
	}
	b, out, err := assemble(false, tr.size)
	if err != nil {
		return SessionDigest{}, 0, 0, err
	}
	if len(b) <= MaxSessionBytes {
		return out, len(b), tr.size, nil
	}

	order := make([]int, len(events))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(events[a].done, events[b].done) })
	var groups [][]int
	for i, idx := range order {
		if i == 0 || events[idx].done != events[order[i-1]].done {
			groups = append(groups, nil)
		}
		groups[len(groups)-1] = append(groups[len(groups)-1], idx)
	}
	extra := make([]int, len(events))
	for _, it := range retries {
		extra[it.owner] += it.size
	}
	for _, it := range denials {
		extra[it.owner] += it.size
	}
	for _, it := range flagged {
		extra[it.owner] += it.size
	}

	base, err := json.Marshal(func() SessionDigest { h := head; h.Truncated = true; return h }())
	if err != nil {
		return SessionDigest{}, 0, 0, err
	}
	size := len(base)
	k := 0
	for k < len(groups) {
		add := 0
		for _, idx := range groups[k] {
			add += events[idx].size + extra[idx]
		}
		if size+add > MaxSessionBytes {
			break
		}
		size += add
		k++
	}
	for {
		for i := range kept {
			kept[i] = false
		}
		for _, g := range groups[:k] {
			for _, idx := range g {
				kept[idx] = true
			}
		}
		covered := tr.size
		if k < len(groups) {
			covered = events[groups[k][0]].done
		}
		b, out, err = assemble(true, covered)
		if err != nil {
			return SessionDigest{}, 0, 0, err
		}
		if len(b) <= MaxSessionBytes {
			return out, len(b), covered, nil
		}
		if k == 0 {
			return SessionDigest{}, 0, 0, fmt.Errorf("digest of %s: %d bytes without events, over the %d byte cap", ref, len(b), MaxSessionBytes)
		}
		k--
	}
}

func take[T any](items []spanned[T], kept []bool, self bool) []T {
	out := []T{}
	for i, it := range items {
		if (self && kept[i]) || (!self && kept[it.owner]) {
			out = append(out, it.v)
		}
	}

	return out
}

func scrubItems(events []spanned[Event], retries []spanned[Retry], denials []spanned[string], flagged []spanned[Flag]) error {
	for i := range events {
		if err := scrubOne(&events[i]); err != nil {
			return err
		}
	}
	for i := range retries {
		if err := scrubOne(&retries[i]); err != nil {
			return err
		}
	}
	for i := range denials {
		if err := scrubOne(&denials[i]); err != nil {
			return err
		}
	}
	for i := range flagged {
		if err := scrubOne(&flagged[i]); err != nil {
			return err
		}
	}

	return nil
}

func scrubOne[T any](it *spanned[T]) error {
	b, err := scrubJSON(&it.v)
	it.size = len(b) + 1

	return err
}

func scrubJSON[T any](v *T) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var tree any
	if err := dec.Decode(&tree); err != nil {
		return nil, err
	}
	if s, ok := tree.(string); ok {
		s, _ = scrub.String(s)
		tree = s
	} else {
		scrub.Tree(tree)
	}
	b, err = json.Marshal(tree)
	if err != nil {
		return nil, err
	}
	var out T
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	*v = out

	return json.Marshal(v)
}

func scrubbed(sd *SessionDigest) ([]byte, error) { return scrubJSON(sd) }

func argsDigest(c *call) string {
	if c.hasCommand {
		return detect.CommandDigest(c.command)
	}
	var buf bytes.Buffer
	in := []byte(c.input)
	if json.Compact(&buf, in) == nil {
		in = buf.Bytes()
	}
	sum := sha256.Sum256(in)

	return hex.EncodeToString(sum[:])[:12]
}

func summary(text string) string {
	for line := range strings.SplitSeq(text, "\n") {
		if l := strings.TrimSpace(line); l != "" {
			s, _ := scrub.String(l)

			return cut(s, SummaryBytes)
		}
	}

	return ""
}

func excerpt(text string) string {
	s, _ := scrub.String(strings.TrimSpace(text))

	return cut(s, ExcerptBytes)
}

func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	i := n
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}

	return s[:i]
}

type SpanFacts struct {
	Harness   string    `json:"harness"`
	SessionID string    `json:"session_id"`
	Span      string    `json:"span"`
	At        time.Time `json:"at,omitzero"`
	Model     string    `json:"model,omitempty"`
	Cwd       string    `json:"cwd,omitempty"`
	CwdExists bool      `json:"cwd_exists"`
	Detector  string    `json:"detector,omitempty"`
	State     string    `json:"state,omitempty"`
}

func Locate(ctx context.Context, env Env, ref, span string) (SpanFacts, error) {
	if err := ctx.Err(); err != nil {
		return SpanFacts{}, err
	}
	h, id, err := ParseRef(ref)
	if err != nil {
		return SpanFacts{}, err
	}
	if span == "" {
		return SpanFacts{}, fmt.Errorf("%s: %w: empty span", ref, ErrSpanNotFound)
	}
	r, _ := readerFor(h)
	if !digestSupported(r) {
		return SpanFacts{}, &RefusedError{Ref: ref, State: StateUnsupportedFormat, Reason: cursorDigestReason}
	}
	cands, _, err := r.candidates(env)
	if state := refusedStore(err); state != "" {
		return SpanFacts{}, &RefusedError{Ref: ref, State: state, Reason: err.Error()}
	}
	c, ok := find(cands, id)
	if !ok {
		return SpanFacts{}, fmt.Errorf("%s: %w", ref, ErrSessionNotFound)
	}
	ev := read(env, r, c, nil, true)
	switch ev.state {
	case StateNew, StateUnknownProject:
	default:
		return SpanFacts{}, &RefusedError{Ref: ref, State: ev.state, Reason: ev.reason}
	}
	facts := SpanFacts{Harness: h, SessionID: id, Span: span, Detector: DetectorFor(h)}
	if ev.state == StateUnknownProject {
		facts.State = StateUnknownProject
	}
	model := ""
	for _, e := range ev.tr.entries {
		if e.model != "" {
			model = e.model
		}
		if e.span != span {
			continue
		}
		facts.At, facts.Model, facts.Cwd = e.at, model, e.cwd
		if e.cwd != "" {
			if info, err := os.Stat(e.cwd); err == nil && info.IsDir() {
				facts.CwdExists = true
			}
		}

		return facts, nil
	}

	return SpanFacts{}, fmt.Errorf("%s: %w: %s", ref, ErrSpanNotFound, span)
}
