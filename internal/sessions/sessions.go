package sessions

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/agentfeedback/agentfeedback/v4/internal/core"
	harnessreg "github.com/agentfeedback/agentfeedback/v4/internal/harness"
	"github.com/agentfeedback/agentfeedback/v4/internal/store"
	"github.com/agentfeedback/agentfeedback/v4/pkg/collect"
	"github.com/agentfeedback/agentfeedback/v4/pkg/scrub"
)

const (
	StateNew               = "new"
	StateProcessed         = "processed"
	StateChanged           = "changed"
	StateAbsent            = "absent"
	StateDisabled          = "disabled"
	StateDenied            = "denied"
	StateCaptureRefused    = "refused"
	StateUnknownProject    = "unknown-project"
	StateUnreadable        = "unreadable"
	StateUnsupportedFormat = "unsupported-format"
)

const StorePresent = "present"

const (
	ChangeAppended  = "appended"
	ChangeTruncated = "truncated"
	ChangeRotated   = "rotated"
)

const (
	OutcomeFiled   = "filed"
	OutcomeNothing = "nothing"
	OutcomeSkipped = "skipped"
)

const (
	DetectorVersion = "1"
	MaxSessionBytes = 64 << 10
	MaxRunBytes     = 256 << 10
	ExcerptBytes    = 240
	SummaryBytes    = 160
	SelectionKey    = "selection"
)

// docs/implementation-rules/internal-sessions.md#environment-and-opening
type Env struct {
	Home            string
	ClaudeConfigDir string
	CodexHome       string
	CopilotHome     string
	GeminiDir       string
	OMPSessionsDir  string
	PiSessionsDir   string
	DataHome        string
	OpenCodeDB      string
	CacheDir        string
	Policy          collect.Policy
	SkillDirs       []harnessreg.SkillDirs
	Now             func() time.Time
	Open            func(path string) (io.ReadCloser, error)
	ctx             context.Context
	captureOnly     bool
	rules           bool
}

func (e Env) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}

	return time.Now()
}

func (e Env) context() context.Context {
	if e.ctx != nil {
		return e.ctx
	}
	return context.Background()
}

func (e Env) reader(r io.Reader) io.Reader {
	if e.ctx == nil && !e.captureOnly {
		return r
	}
	return &captureContextReader{Reader: r, ctx: e.context(), captureOnly: e.captureOnly}
}

func (e Env) open(path string) (io.ReadCloser, error) {
	if err := e.context().Err(); err != nil {
		return nil, err
	}
	open := e.Open
	if open == nil {
		open = func(path string) (io.ReadCloser, error) { return os.Open(path) }
	}
	f, err := open(path)
	if err != nil {
		return nil, err
	}
	if e.ctx == nil && !e.captureOnly {
		return f, nil
	}
	return &captureTee{Reader: e.reader(f), Closer: f}, nil
}

type reader interface {
	harness() string
	name() string
	location(env Env) string
	candidates(env Env) ([]candidate, []problem, error)
	gate(env Env, c candidate) (state, reason string)
	load(env Env, c candidate) (*transcript, error)
}

var errUnsupported = errors.New("unsupported session store format")

var readerOrder = []string{"claude-code", "codex", "copilot", "cursor", "gemini-cli", "omp", "pi", "opencode-v1", "opencode-v2"}

var registered = map[string]reader{}

var readers []reader

func register(r reader) {
	h := r.harness()
	if !slices.Contains(readerOrder, h) {
		panic("sessions: reader for harness " + h + " is not in readerOrder")
	}
	if _, ok := registered[h]; ok {
		panic("sessions: reader for harness " + h + " registered twice")
	}
	registered[h] = r
	var out []reader
	for _, name := range readerOrder {
		if r, ok := registered[name]; ok {
			out = append(out, r)
		}
	}
	readers = out
}

func DetectorFor(harness string) string {
	r, ok := readerFor(harness)
	if !ok || !digestSupported(r) {
		return ""
	}

	return r.name() + "/" + DetectorVersion
}

func loadFile(env Env, c candidate, parse func(r io.Reader) (*transcript, error)) (*transcript, error) {
	f, err := env.open(c.path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	return parse(f)
}

func readerFor(harness string) (reader, bool) {
	harness = harnessreg.CanonicalName(harness)
	for _, r := range readers {
		if r.harness() == harness {
			return r, true
		}
	}

	return nil, false
}

func Harnesses() []string {
	out := make([]string, len(readers))
	for i, r := range readers {
		out[i] = r.harness()
	}

	return out
}

type problem struct {
	path   string
	dir    bool
	reason string
}

func (p problem) String() string { return p.path + ": " + p.reason }

func (p problem) hides(path string) bool {
	if p.dir {
		return filepath.Dir(path) == p.path
	}

	return path == p.path
}

func hiddenBy(problems []problem, path string) (problem, bool) {
	for _, p := range problems {
		if p.hides(path) {
			return p, true
		}
	}

	return problem{}, false
}

func unlisted(problems []problem, path string) (state, reason string) {
	if p, ok := hiddenBy(problems, path); ok {
		if p.dir {
			return StateUnreadable, "sessions in " + p.path + " could not be listed: " + p.reason
		}

		return StateUnreadable, p.reason
	}

	return StateAbsent, ""
}

type candidate struct {
	sessionID string
	path      string
	project   string
	cwd       string
	mtime     time.Time
	gated     *gatedMeta
	cursor    *cursorIndex
	omp       *ompMeta
}

func gateCwd(env Env, c candidate) (state, reason string) {
	if env.Policy.Disabled {
		return StateDisabled, collect.ReasonDisabled
	}
	if c.cwd == "" {
		return "", ""
	}

	return cwdPolicy(env, []string{c.cwd})
}

type Counts struct {
	Entries    int `json:"entries"`
	Prompts    int `json:"prompts"`
	ToolCalls  int `json:"tool_calls"`
	ToolErrors int `json:"tool_errors"`
	Interrupts int `json:"interrupts"`
	Denials    int `json:"denials"`
	Unparsed   int `json:"unparsed"`
}

type Store struct {
	Harness  string   `json:"harness"`
	Location string   `json:"location"`
	State    string   `json:"state"`
	Problems []string `json:"problems,omitempty"`
}

type Session struct {
	Ref        string         `json:"ref"`
	Harness    string         `json:"harness"`
	SessionID  string         `json:"session_id"`
	Path       string         `json:"path"`
	Project    string         `json:"project,omitempty"`
	Cwds       []string       `json:"cwds,omitempty"`
	Start      time.Time      `json:"start,omitzero"`
	End        time.Time      `json:"end,omitzero"`
	Counts     *Counts        `json:"counts,omitempty"`
	SkillsUsed []SessionSkill `json:"skills_used,omitempty"`
	State      string         `json:"state"`
	Reason     string         `json:"reason,omitempty"`
}

type Listing struct {
	Stores   []Store   `json:"stores"`
	Sessions []Session `json:"sessions"`
}

type ListOptions struct {
	Harness     string
	Since       time.Time
	Unprocessed bool
	Projects    []string
}

type evaluated struct {
	r      reader
	c      candidate
	state  string
	reason string
	tr     *transcript
	from   int64
	row    *store.SessionSeen
	cwds   []string
}

func (ev *evaluated) session() Session {
	s := Session{
		Ref: Ref(ev.r.harness(), ev.c.sessionID), Harness: ev.r.harness(), SessionID: ev.c.sessionID,
		Path: scrubString(ev.c.path), State: ev.state, Reason: ev.reason,
	}
	if ev.tr != nil {
		if len(ev.tr.cwds) > 0 {
			s.Project = scrubString(ev.tr.cwds[0])
		}
		for _, cwd := range ev.tr.cwds {
			s.Cwds = append(s.Cwds, scrubString(cwd))
		}
		s.Start, s.End = ev.tr.start, ev.tr.end
		c := ev.tr.total
		s.Counts = &c
	}

	return s
}

func scrubString(s string) string {
	out, _ := scrub.String(s)

	return out
}

func (ev *evaluated) lastSeen() time.Time {
	if ev.tr != nil && !ev.tr.end.IsZero() {
		return ev.tr.end
	}

	return ev.c.mtime
}

func read(env Env, r reader, c candidate, row *store.SessionSeen, full bool) *evaluated {
	ev := &evaluated{r: r, c: c, row: row}
	if ev.state, ev.reason = r.gate(env, c); ev.state != "" {
		return ev
	}
	if full && !digestSupported(r) {
		ev.state, ev.reason = StateUnsupportedFormat, cursorDigestReason
		return ev
	}
	tr, err := r.load(env, c)
	switch {
	case errors.Is(err, errUnsupported):
		ev.state, ev.reason = StateUnsupportedFormat, err.Error()

		return ev
	case err != nil:
		ev.state, ev.reason = StateUnreadable, ioReason(err)

		return ev
	}
	if tr.parsed == 0 {
		ev.state = StateUnsupportedFormat

		return ev
	}
	ev.cwds = tr.cwds
	if state, reason := cwdPolicy(env, tr.cwds); state != "" {
		ev.state, ev.reason = state, reason

		return ev
	}
	tr.summarise(full)
	ev.tr = tr
	if len(tr.cwds) == 0 {
		ev.state = StateUnknownProject

		return ev
	}
	ev.state, ev.reason, ev.from = watermark(tr, row)

	return ev
}

func ioReason(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}

	return err.Error()
}

func cwdPolicy(env Env, cwds []string) (state, reason string) {
	for _, cwd := range cwds {
		var d collect.Decision
		if info, err := os.Stat(cwd); err == nil && info.IsDir() {
			d = collect.Check(cwd, env.Home, env.Policy)
		} else {
			d = collect.CheckUser(cwd, env.Home, env.Policy)
		}
		if !d.Disabled {
			continue
		}
		switch d.Reason {
		case collect.ReasonDisabled, collect.ReasonRepoDisabled:
			return StateDisabled, d.Reason
		default:
			if state == "" {
				state, reason = StateDenied, d.Reason
			}
		}
	}

	return state, reason
}

func watermark(tr *transcript, row *store.SessionSeen) (state, reason string, from int64) {
	if row == nil || row.ProcessedAt == nil || row.ProcessedSize == nil {
		return StateNew, "", 0
	}
	switch {
	case tr.head != row.ProcessedHead:
		return StateChanged, ChangeRotated, 0
	case tr.size < *row.ProcessedSize:
		return StateChanged, ChangeTruncated, 0
	case tr.size > *row.ProcessedSize:
		return StateChanged, ChangeAppended, *row.ProcessedSize
	}

	return StateProcessed, "", 0
}

func Ref(harness, sessionID string) string {
	return harnessreg.CanonicalName(harness) + ":" + sessionID
}

func ParseRef(ref string) (harness, sessionID string, err error) {
	harness, sessionID, ok := strings.Cut(ref, ":")
	harness = harnessreg.CanonicalName(harness)
	if !ok || sessionID == "" {
		return "", "", fmt.Errorf("session ref %q: want <harness>:<session id>", ref)
	}
	if _, ok := readerFor(harness); !ok {
		return "", "", fmt.Errorf("session ref %q: no session reader for harness %q (have %s)", ref, harness, strings.Join(Harnesses(), ", "))
	}
	if strings.ContainsAny(sessionID, `/\#`) || sessionID == "." || sessionID == ".." {
		return "", "", fmt.Errorf("session ref %q: invalid session id", ref)
	}

	return harness, sessionID, nil
}

func selectReaders(harness string) ([]reader, error) {
	if harness == "" {
		return readers, nil
	}
	r, ok := readerFor(harness)
	if !ok {
		return nil, fmt.Errorf("no session reader for harness %q (have %s)", harness, strings.Join(Harnesses(), ", "))
	}

	return []reader{r}, nil
}

func rowsByID(ctx context.Context, db *store.DB, harness string) (map[string]*store.SessionSeen, error) {
	out := map[string]*store.SessionSeen{}
	err := db.Read(ctx, func(q store.Querier) error {
		rows, err := store.ListSessions(ctx, q, harness)
		for i := range rows {
			out[rows[i].SessionID] = &rows[i]
		}

		return err
	})

	return out, err
}

func storeState(env Env, r reader) (Store, []candidate, []problem) {
	st := Store{Harness: r.harness(), Location: r.location(env), State: StorePresent}
	cands, problems, err := r.candidates(env)
	for _, p := range problems {
		st.Problems = append(st.Problems, scrubString(p.String()))
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		st.State = StateAbsent
	case errors.Is(err, errUnsupported):
		st.State = StateUnsupportedFormat
	case err != nil:
		st.State = StateUnreadable
	}

	return st, cands, problems
}

func evaluateAll(ctx context.Context, db *store.DB, env Env, r reader, since time.Time) (Store, []*evaluated, []Session, error) {
	st, cands, problems := storeState(env, r)
	rows, err := rowsByID(ctx, db, r.harness())
	if err != nil {
		return st, nil, nil, err
	}
	var evs []*evaluated
	seen := map[string]bool{}
	for _, c := range cands {
		if err := ctx.Err(); err != nil {
			return st, nil, nil, err
		}
		seen[c.sessionID] = true
		// docs/implementation-rules/internal-sessions.md#listing
		if !since.IsZero() && c.mtime.Before(since) {
			continue
		}
		ev := read(env, r, c, rows[c.sessionID], false)
		if !since.IsZero() && ev.lastSeen().Before(since) {
			continue
		}
		evs = append(evs, ev)
	}
	var absent []Session
	for id, row := range rows {
		if seen[id] {
			continue
		}
		state, reason := unlisted(problems, row.Path)
		absent = append(absent, Session{Ref: Ref(r.harness(), id), Harness: r.harness(), SessionID: id, Path: scrubString(row.Path), State: state, Reason: reason})
	}

	return st, evs, absent, nil
}

func (ev *evaluated) inProject(projects []string) bool {
	dirs := ev.cwds
	if len(dirs) == 0 {
		if ev.c.cwd != "" {
			dirs = append(dirs, ev.c.cwd)
		}
		if ev.c.gated != nil && ev.c.gated.cwd != "" {
			dirs = append(dirs, ev.c.gated.cwd)
		}
		if ev.r.harness() == HarnessClaudeCode && ev.c.project != "" && withinAny(ev.c.project, projects, collect.FoldCase()) {
			return true
		}
	}
	for _, d := range dirs {
		for _, p := range projects {
			if collect.Within(d, p) {
				return true
			}
		}
	}

	return false
}

func List(ctx context.Context, db *store.DB, env Env, opts ListOptions) (Listing, error) {
	rs, err := selectReaders(opts.Harness)
	if err != nil {
		return Listing{}, err
	}
	out := Listing{Stores: []Store{}, Sessions: []Session{}}
	type keyed struct {
		s    Session
		when time.Time
	}
	var all []keyed
	skills := newSkillIndex(env)
	for _, r := range rs {
		st, evs, absent, err := evaluateAll(ctx, db, env, r, opts.Since)
		if err != nil {
			return Listing{}, err
		}
		out.Stores = append(out.Stores, st)
		for _, ev := range evs {
			if len(opts.Projects) > 0 && !ev.inProject(opts.Projects) {
				continue
			}
			s := ev.session()
			s.SkillsUsed = skills.used(ev.tr, 0)
			all = append(all, keyed{s, ev.lastSeen()})
		}
		if len(opts.Projects) > 0 {
			continue
		}
		for _, s := range absent {
			all = append(all, keyed{s, time.Time{}})
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if !all[i].when.Equal(all[j].when) {
			return all[i].when.Before(all[j].when)
		}

		return all[i].s.Ref < all[j].s.Ref
	})
	for _, k := range all {
		if opts.Unprocessed && k.s.State != StateNew && k.s.State != StateChanged {
			continue
		}
		out.Sessions = append(out.Sessions, k.s)
	}

	return out, nil
}

func Mark(ctx context.Context, db *store.DB, env Env, refs []string, outcome string, uids []string) error {
	switch outcome {
	case OutcomeFiled, OutcomeNothing, OutcomeSkipped:
	default:
		return fmt.Errorf("outcome %q: want %s, %s or %s", outcome, OutcomeFiled, OutcomeNothing, OutcomeSkipped)
	}
	if len(refs) == 0 {
		return errors.New("mark: no session ref given")
	}
	if err := CheckUIDs(uids); err != nil {
		return err
	}
	if uids == nil {
		uids = []string{}
	}
	refsJSON, err := json.Marshal(uids)
	if err != nil {
		return err
	}
	type target struct{ ref, harness, id string }
	targets := make([]target, 0, len(refs))
	for _, ref := range refs {
		h, id, err := ParseRef(ref)
		if err != nil {
			return err
		}
		targets = append(targets, target{Ref(h, id), h, id})
	}
	now := env.now().UnixMicro()

	return db.Write(ctx, func(q store.Querier) error {
		for _, t := range targets {
			if err := store.MarkSession(ctx, q, t.harness, t.id, now, outcome, refsJSON); err != nil {
				if errors.Is(err, store.ErrNotDigested) {
					return fmt.Errorf("%s: %w; run sessions digest on it first", t.ref, err)
				}

				return err
			}
		}

		return nil
	})
}

var ErrInvalidUID = errors.New("not a submission uid")

func CheckUIDs(uids []string) error {
	for _, u := range uids {
		if !core.ValidUID(u) {
			return fmt.Errorf("uid %q: %w; pass the uid submit printed", u, ErrInvalidUID)
		}
	}

	return nil
}

type Selection struct {
	Harnesses []string `json:"harnesses"`
	Since     string   `json:"since"`
	Limit     int      `json:"limit"`
}

type HarnessStatus struct {
	Harness  string         `json:"harness"`
	Location string         `json:"location"`
	Store    string         `json:"store"`
	Problems []string       `json:"problems,omitempty"`
	States   map[string]int `json:"states"`
}

type StatusOutput struct {
	Harnesses []HarnessStatus `json:"harnesses"`
	Selection *Selection      `json:"selection,omitempty"`
}

func Status(ctx context.Context, db *store.DB, env Env) (StatusOutput, error) {
	out := StatusOutput{Harnesses: []HarnessStatus{}}
	for _, r := range readers {
		st, evs, absent, err := evaluateAll(ctx, db, env, r, time.Time{})
		if err != nil {
			return StatusOutput{}, err
		}
		hs := HarnessStatus{Harness: r.harness(), Location: st.Location, Store: st.State, Problems: st.Problems, States: map[string]int{}}
		for _, ev := range evs {
			hs.States[ev.state]++
		}
		for _, s := range absent {
			hs.States[s.State]++
		}
		out.Harnesses = append(out.Harnesses, hs)
	}
	var raw string
	var ok bool
	if err := db.Read(ctx, func(q store.Querier) error {
		var err error
		raw, ok, err = store.TriageState(ctx, q, SelectionKey)

		return err
	}); err != nil {
		return StatusOutput{}, err
	}
	if ok {
		var sel Selection
		if err := json.Unmarshal([]byte(raw), &sel); err != nil {
			return StatusOutput{}, fmt.Errorf("saved selection: %w", err)
		}
		for i, h := range sel.Harnesses {
			sel.Harnesses[i] = harnessreg.CanonicalName(h)
		}
		out.Selection = &sel
	}

	return out, nil
}

func SetSelection(ctx context.Context, db *store.DB, sel Selection) error {
	sel.Harnesses = slices.Clone(sel.Harnesses)
	for i, h := range sel.Harnesses {
		h = harnessreg.CanonicalName(h)
		sel.Harnesses[i] = h
		if !slices.Contains(Harnesses(), h) {
			return fmt.Errorf("selection: no session reader for harness %q", h)
		}
	}
	if sel.Limit < 0 {
		return fmt.Errorf("selection: limit must not be negative, got %d", sel.Limit)
	}
	if sel.Harnesses == nil {
		sel.Harnesses = []string{}
	}
	b, err := json.Marshal(sel)
	if err != nil {
		return err
	}

	return db.Write(ctx, func(q store.Querier) error { return store.SetTriageState(ctx, q, SelectionKey, string(b)) })
}

func Key(harness, sessionID, span string, ordinal int, detectorVersion string) string {
	harness = harnessreg.CanonicalName(harness)
	if harness == "opencode-v1" {
		harness = "opencode"
	}
	sum := sha256.Sum256([]byte(harness + "\x00" + sessionID + "\x00" + span + "\x00" + strconv.Itoa(ordinal) + "\x00" + detectorVersion))

	return "session-scan-" + hex.EncodeToString(sum[:])
}
