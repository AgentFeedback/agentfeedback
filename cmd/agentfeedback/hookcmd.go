package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/agentfeedback/agentfeedback/v4/internal/detect"
	"github.com/agentfeedback/agentfeedback/v4/internal/harness"
	"github.com/agentfeedback/agentfeedback/v4/pkg/client"
	"github.com/agentfeedback/agentfeedback/v4/pkg/collect"
)

const hookSynopsis = "hook <harness> <event>"

const hookStdinMax = 1 << 20

var (
	hookStdinWait  = time.Second
	hookDetectWait = 1500 * time.Millisecond
)

// docs/implementation-rules/cmd-agentfeedback.md#hook
const hookWriteMargin = 100 * time.Millisecond

type exitStatus int

func (e exitStatus) Error() string { return "exit status " + strconv.Itoa(int(e)) }
func (e exitStatus) Unwrap() error { return errReported }

type lastRun struct {
	TS          string `json:"ts"`
	Event       string `json:"event"`
	SessionsDir string `json:"sessions_dir,omitempty"`
}

func hookLastRunPath(cache, name string) string {
	// docs/implementation-rules/cmd-agentfeedback.md#hook
	if name == "opencode-v1" {
		name = "opencode"
	}
	return filepath.Join(cache, "hooks", name+".json")
}

func hookSpawnErrorPath(cache, name string) string {
	// docs/implementation-rules/cmd-agentfeedback.md#hook
	if name == "opencode-v1" {
		name = "opencode"
	}
	return filepath.Join(cache, "hooks", name+".spawn-error.json")
}

func runHook(args []string, stdin io.Reader, stdout, _ io.Writer) error {
	start := time.Now()
	skipStartupPass = true
	if len(args) != 2 || !harness.Known(args[0]) {
		drain(stdin)

		return nil
	}
	name, event := harness.CanonicalName(args[0]), args[1]
	cache, cerr := cacheDir(os.Getenv)
	fail := func(err error) {
		if cerr != nil {
			return
		}
		if !logSchemaTooNew(cache, err) {
			client.LogTo(cache, client.Outcome{Outcome: client.OutcomeError, Reason: "hook " + name + " " + oneLine(event) + ": " + oneLine(err.Error())}, nowFunc(), io.Discard)
		}
	}
	read := make(chan []byte, 1)
	go func() {
		payload, _ := io.ReadAll(io.LimitReader(stdin, hookStdinMax+1))
		read <- payload
		_, _ = io.Copy(io.Discard, stdin)
	}()
	var payload []byte
	stdinTimer := time.NewTimer(time.Until(start.Add(hookStdinWait)))
	select {
	case payload = <-read:
		stdinTimer.Stop()
	case <-stdinTimer.C:
		fail(errors.New("stdin did not end within the hook's deadline; the payload was not read"))
	}
	if cerr != nil || !detect.KnownEvent(name, event) {
		return nil
	}
	if err := writeLastRun(cache, name, event, nowFunc()); err != nil {
		fail(err)
	}
	ev, ok := detect.Parse(name, event, payload)
	if !ok || len(payload) > hookStdinMax {
		return nil
	}

	flush := func() {
		if !ev.EndsTurn {
			return
		}
		mf := modeFlags{}
		if m, err := resolveMode(mf, os.Getenv); err != nil {
			fail(err)
		} else if m.Mode == modeRemote {
			sendWait, flushWait, sweepWait := flushHookSend, flushHookDeadline, flushHookDeadline
			if name == "cline" {
				// docs/harnesses.md#the-hook-and-its-nudge
				sendWait = min(sendWait, time.Second)
				flushWait = min(flushWait, 1500*time.Millisecond)
				sweepWait = min(sweepWait, 1800*time.Millisecond)
			}
			boundedHook(start.Add(sendWait), start.Add(flushWait), "hook "+name+" "+oneLine(event), mf)
			triggerCaptureSweep(os.Getenv, mf, start.Add(sweepWait))
		}
	}
	type result struct {
		out    []byte
		status int
	}
	deadline := start.Add(hookDetectWait)
	// docs/implementation-rules/cmd-agentfeedback.md#hook
	var abandoned atomic.Bool
	detectFail := func(err error) {
		if !abandoned.Load() {
			fail(err)
		}
	}
	done := make(chan result, 1)
	go func() {
		out, status := hookDetect(cache, name, event, ev, deadline.Add(-hookWriteMargin), detectFail)
		done <- result{out, status}
	}()
	detectTimer := time.NewTimer(time.Until(deadline))
	defer detectTimer.Stop()
	var res result
	select {
	case res = <-done:
	case <-detectTimer.C:
		abandoned.Store(true)
		fail(errors.New("the detect part ran past its deadline; no note"))
		flush()

		return nil
	}
	if len(res.out) > 0 {
		if _, err := stdout.Write(res.out); err != nil {
			fail(err)
		}
	}
	flush()
	if res.status != 0 {
		return exitStatus(res.status)
	}

	return nil
}

func drain(stdin io.Reader) {
	go func() { _, _ = io.Copy(io.Discard, stdin) }()
}

func hookDetect(cache, name, event string, ev detect.Event, deadline time.Time, fail func(error)) ([]byte, int) {
	now := nowFunc()
	if err := detect.Prune(cache, now, client.FiledDir(cache)); err != nil {
		fail(err)
	}
	if ev.SessionID == "" || ev.Class == "" {
		return nil, 0
	}
	cfg := detect.Defaults()
	if path, err := configPath(os.Getenv); err != nil {
		fail(err)
		cfg.Nudge = false
	} else if file, _, err := loadFileConfig(path); err != nil {
		fail(err)
		cfg.Nudge = false
	} else {
		cfg = file.Detect.config()
		if ev.Cwd != "" && filepath.IsAbs(ev.Cwd) {
			d := collect.Check(ev.Cwd, "", file.Collect)
			if d.Disabled || d.NudgeOff {
				cfg.Nudge = false
			}
		} else if file.Collect.Disabled || file.Collect.OptInOnly {
			cfg.Nudge = false
		}
	}
	var dec detect.Decision
	err := detect.Update(cache, name, ev.SessionID, deadline, func(st *detect.State) {
		if name == "cursor" {
			home, _ := os.UserHomeDir()
			// docs/implementation-rules/cmd-agentfeedback.md#hook
			st.Cursor = hookCursorSession(home, ev.Cursor)
		}
		dec = detect.Decide(st, detect.Input{
			Harness: name, Event: event, Ev: ev, Config: cfg, Now: now,
			Filed: func() bool {
				return filedInSession(cache, ev.SessionID) || filedInSession(cache, detect.CleanSessionID(ev.SessionID))
			},
		})
	})
	if err != nil {
		fail(err)

		return nil, 0
	}
	if !dec.Nudge {
		return nil, 0
	}

	return detect.Render(name, event, detect.Text(name, ev.SessionID, dec.Facts))
}

// docs/session-stores.md#cursor
func hookCursorSession(home string, session detect.CursorSession) *detect.CursorSession {
	if session.ConversationID == "" || strings.ContainsAny(session.ConversationID, `/\#`) ||
		session.ConversationID == "." || session.ConversationID == ".." || !filepath.IsAbs(home) ||
		!filepath.IsAbs(session.TranscriptPath) || strings.ContainsRune(session.TranscriptPath, '\x00') {
		return nil
	}
	path := filepath.Clean(session.TranscriptPath)
	rel, err := filepath.Rel(filepath.Clean(home), path)
	if err != nil || rel == "." || rel == ".." || filepath.IsAbs(rel) ||
		strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil
	}
	session.TranscriptPath = path
	for i, root := range session.WorkspaceRoots {
		if !filepath.IsAbs(root) || strings.ContainsRune(root, '\x00') {
			session.WorkspaceRoots = nil
			break
		}
		session.WorkspaceRoots[i] = filepath.Clean(root)
	}
	if session.Cwd != "" {
		if !filepath.IsAbs(session.Cwd) || strings.ContainsRune(session.Cwd, '\x00') {
			return nil
		}
		session.Cwd = filepath.Clean(session.Cwd)
	}

	return &session
}

func writeLastRun(cache, name, event string, now time.Time) error {
	if len(event) > 64 {
		event = event[:64]
	}
	record := lastRun{TS: now.UTC().Format(time.RFC3339), Event: event}
	if name == "omp" || name == "pi" {
		if root := os.Getenv("PI_CODING_AGENT_DIR"); filepath.IsAbs(root) {
			record.SessionsDir = filepath.Join(root, "sessions")
		}
		if root := os.Getenv("PI_CODING_AGENT_SESSION_DIR"); name == "pi" && filepath.IsAbs(root) {
			record.SessionsDir = filepath.Clean(root)
		}
	}
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	path := hookLastRunPath(cache, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+name+"-*.tmp")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(append(data, '\n'))
	if err := errors.Join(werr, tmp.Chmod(0o600), tmp.Close()); err != nil {
		_ = os.Remove(tmp.Name())

		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name())

		return err
	}

	return nil
}

// docs/implementation-rules/cmd-agentfeedback.md#hook
func filedInSession(cache, sessionID string) bool {
	_, err := os.Stat(client.FiledMarkerPath(cache, sessionID))

	return err == nil
}
