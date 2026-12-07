package capture

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/agentfeedback/agentfeedback/v4/pkg/client"
)

const cooperativeGrace = 15 * time.Second
const finalizationGrace = 3 * time.Second
const DefaultPushBudget = 90 * time.Second
const DefaultQuiet = defaultQuiet

const sweepControlEnv = "AGENTFEEDBACK_CAPTURE_SWEEP"

// docs/implementation-rules/internal-capture.md#automatic-sweep
type SweepOptions struct {
	Policy     Policy
	Config     Config
	Executable string
	Args       []string
	Env        []string
	Clock      func() time.Time
}

type LastRun struct {
	Started        time.Time  `json:"started"`
	Finished       time.Time  `json:"finished"`
	Pushed         int        `json:"pushed"`
	Replayed       int        `json:"replayed"`
	Skipped        int        `json:"skipped"`
	Deferred       int        `json:"deferred"`
	Errors         int        `json:"errors"`
	SuspendedUntil *time.Time `json:"suspended_until"`
}

type sweepControl struct {
	Handle   string    `json:"handle"`
	Token    string    `json:"token"`
	Cache    string    `json:"cache"`
	DataDir  string    `json:"data_dir"`
	Started  time.Time `json:"started"`
	Pending  string    `json:"pending"`
	ReadyAt  time.Time `json:"ready_at"`
	Deadline time.Time `json:"deadline"`
}

type sweepStart struct {
	Started time.Time `json:"started"`
}

func Sweep(cache, dataDir string, opts SweepOptions) error {
	if !usablePolicy(opts.Policy) {
		return nil
	}
	clock := opts.Clock
	if clock == nil {
		clock = time.Now
	}
	now := clock().UTC()
	quiet := opts.Config.Quiet
	if quiet <= 0 {
		quiet = defaultQuiet
	}
	cache, dataDir, err := sweepDirectories(cache, dataDir)
	if err != nil {
		return err
	}
	if err := ensureSweepDir(cache); err != nil {
		return err
	}
	var signal [32]byte
	if _, err := rand.Read(signal[:]); err != nil {
		return err
	}
	pending := hex.EncodeToString(signal[:])
	if err := atomicSweepWrite(filepath.Join(cache, "push.pending"), []byte(pending)); err != nil {
		return err
	}
	lock, locked, err := openSweepLock(filepath.Join(cache, "push.lock"))
	if err != nil || !locked {
		return err
	}
	// docs/implementation-rules/internal-capture.md#automatic-sweep
	defer func() { _ = lock.Close() }()
	startedPath := filepath.Join(cache, "push.last-started")
	previous, err := readSweepFile(startedPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	readyAt := now
	if len(previous) > 0 {
		var last sweepStart
		if json.Unmarshal(previous, &last) == nil && !last.Started.After(now) {
			if next := last.Started.Add(quiet); next.After(readyAt) {
				readyAt = next
			}
		}
	}
	var token [32]byte
	if _, err := rand.Read(token[:]); err != nil {
		return err
	}
	budget := opts.Config.PushBudget
	if budget <= 0 {
		budget = DefaultPushBudget
	}
	control := sweepControl{Deadline: now.Add(quiet).Add(quiet).Add(budget), Token: hex.EncodeToString(token[:]), Cache: cache, DataDir: dataDir, Started: now, Pending: pending, ReadyAt: readyAt}
	metadata, err := json.Marshal(control)
	if err != nil {
		return err
	}
	if err := lock.Truncate(0); err != nil {
		return err
	}
	if _, err := lock.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if _, err := lock.Write(append(metadata, '\n')); err != nil {
		return err
	}
	if err := lock.Sync(); err != nil {
		return err
	}
	executable := opts.Executable
	if executable == "" {
		executable, err = os.Executable()
		if err != nil {
			return err
		}
	}
	args := opts.Args
	if args == nil {
		args = []string{"sessions", "push", "--due", "--json"}
	}
	cmd := exec.Command(executable, args...)
	control.Handle, err = detachSweep(cmd, lock)
	if err != nil {
		return err
	}
	controlJSON, err := json.Marshal(control)
	if err != nil {
		return err
	}
	env := opts.Env
	if env == nil {
		env = os.Environ()
	}
	cmd.Env = make([]string, 0, len(env)+1)
	for _, entry := range env {
		if !strings.HasPrefix(strings.ToUpper(entry), sweepControlEnv+"=") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, sweepControlEnv+"="+string(controlJSON))
	if err := writeSweepJSON(startedPath, sweepStart{Started: now}); err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		var restoreErr error
		if len(previous) == 0 {
			restoreErr = os.Remove(startedPath)
		} else {
			restoreErr = atomicSweepWrite(startedPath, previous)
		}
		return errors.Join(fmt.Errorf("sessions: cannot start sweep: %w", err), restoreErr)
	}
	// docs/sessions.md#automatic-sweep
	go func() { _ = cmd.Wait() }()
	return nil
}

// docs/implementation-rules/internal-capture.md#automatic-sweep
type SweepRun struct {
	lock           *os.File
	cache          string
	started        time.Time
	mu             sync.Mutex
	pending        string
	readyAt        time.Time
	deadline       time.Time
	clock          func() time.Time
	timer          *time.Timer
	active         atomic.Bool
	statuses       map[string]string
	inPass         bool
	failed         bool
	suspendedUntil *time.Time
}

// docs/implementation-rules/internal-capture.md#automatic-sweep
func AcceptSweep(cache, dataDir string) (*SweepRun, error) {
	raw := os.Getenv(sweepControlEnv)
	if raw == "" {
		return nil, nil
	}
	var control sweepControl
	if err := json.Unmarshal([]byte(raw), &control); err != nil || control.Token == "" || control.Started.IsZero() {
		return nil, errors.New("sessions: invalid sweep handoff")
	}
	cache, dataDir, err := sweepDirectories(cache, dataDir)
	if err != nil {
		return nil, err
	}
	if cache != control.Cache || dataDir != control.DataDir {
		return nil, errors.New("sessions: sweep directory mismatch")
	}
	handle, err := strconv.ParseUint(control.Handle, 10, 64)
	if err != nil || handle <= 2 || uint64(uintptr(handle)) != handle {
		return nil, errors.New("sessions: invalid sweep handle")
	}
	lock := os.NewFile(uintptr(handle), "capture sweep lock")
	if lock == nil {
		return nil, errors.New("sessions: missing sweep handle")
	}
	fail := func(err error) (*SweepRun, error) {
		_ = lock.Close()
		return nil, err
	}
	if err := validateSweepFile(lock, filepath.Join(cache, "push.lock")); err != nil {
		return fail(err)
	}
	if _, err := lock.Seek(0, io.SeekStart); err != nil {
		return fail(err)
	}
	metadata, err := io.ReadAll(io.LimitReader(lock, 4097))
	if err != nil || len(metadata) > 4096 {
		return fail(errors.New("sessions: invalid sweep lock metadata"))
	}
	var owner sweepControl
	if err := json.Unmarshal(metadata, &owner); err != nil || owner.Token != control.Token || owner.Cache != cache || owner.DataDir != dataDir || !owner.Started.Equal(control.Started) || owner.Deadline.IsZero() {
		return fail(errors.New("sessions: sweep ownership mismatch"))
	}
	if err := acceptSweepLock(lock); err != nil {
		return fail(err)
	}
	if err := os.Unsetenv(sweepControlEnv); err != nil {
		return fail(err)
	}
	return &SweepRun{lock: lock, cache: cache, started: control.Started, pending: control.Pending, readyAt: owner.ReadyAt, deadline: owner.Deadline}, nil
}

func (r *SweepRun) Started() time.Time { return r.started }

func (r *SweepRun) Deadline() time.Time { return r.deadline }

// docs/implementation-rules/internal-capture.md#automatic-sweep
func (r *SweepRun) Watch(clock func() time.Time, exit func(int)) {
	r.watch(clock, exit, client.LogTo)
}

func (r *SweepRun) watch(clock func() time.Time, exit func(int), logTo func(string, client.Outcome, time.Time, io.Writer)) {
	r.clock = clock
	r.statuses = make(map[string]string)
	r.active.Store(true)
	r.timer = time.AfterFunc(r.deadline.Add(cooperativeGrace).Sub(clock()), func() {
		force := time.AfterFunc(finalizationGrace, func() {
			if r.active.CompareAndSwap(true, false) {
				exit(1)
			}
		})
		defer force.Stop()
		r.mu.Lock()
		defer r.mu.Unlock()
		if !r.active.Load() || r.lock == nil {
			return
		}
		last := r.summary()
		if r.inPass {
			last.Deferred++
		}
		outcome := client.Outcome{Outcome: client.OutcomeSubmitted, Reason: "session sweep stopped at deadline: push_budget"}
		err := r.finish(last)
		code := 0
		if err != nil || last.Errors > 0 {
			code = 1
			outcome.Outcome = client.OutcomeError
		}
		if err != nil {
			outcome.Reason += "; finalization failed"
		}
		logTo(r.cache, outcome, last.Finished, io.Discard)
		if r.active.CompareAndSwap(true, false) {
			exit(code)
		}
	})
}

func (r *SweepRun) StopWatch() {
	r.active.Store(false)
	if r.timer != nil {
		r.timer.Stop()
	}
}

func (r *SweepRun) StartPass() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.inPass = true
}

func (r *SweepRun) EndPass(pass []PushResult, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failed = err != nil
	r.inPass = false
	for _, result := range pass {
		r.statuses[result.SessionKey] = result.Status
	}
}

func (r *SweepRun) Summary(suspendedUntil *time.Time, failed bool) LastRun {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failed = r.failed || failed
	r.suspendedUntil = suspendedUntil
	return r.summary()
}

func (r *SweepRun) summary() LastRun {
	last := LastRun{Started: r.started, Finished: r.clock(), SuspendedUntil: r.suspendedUntil}
	for _, status := range r.statuses {
		switch status {
		case "pushed":
			last.Pushed++
		case "replayed":
			last.Replayed++
		case "deferred", "suspended":
			last.Deferred++
		case "error":
			last.Errors++
		default:
			last.Skipped++
		}
	}
	if r.failed && last.Errors == 0 {
		last.Errors++
	}
	return last
}

func (r *SweepRun) Begin(ctx context.Context) error {
	if delay := time.Until(r.readyAt); delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	pending, err := readSweepFile(filepath.Join(r.cache, "push.pending"))
	if err != nil {
		return err
	}
	r.pending = string(pending)
	return nil
}

func (r *SweepRun) Continue(last LastRun, retryAt time.Time) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !retryAt.IsZero() {
		r.readyAt = retryAt
		return true, nil
	}
	if err := r.finish(last); err != nil {
		r.StopWatch()
		return false, err
	}
	pending, err := readSweepFile(filepath.Join(r.cache, "push.pending"))
	if err != nil || string(pending) == r.pending {
		r.StopWatch()
		return false, err
	}
	lock, locked, err := openSweepLock(filepath.Join(r.cache, "push.lock"))
	if err != nil || !locked {
		r.StopWatch()
		return false, err
	}
	r.lock = lock
	r.readyAt = time.Time{}
	return true, nil
}

// docs/implementation-rules/internal-capture.md#automatic-sweep
func (r *SweepRun) Finish(last LastRun) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	defer r.StopWatch()
	return r.finish(last)
}

func (r *SweepRun) finish(last LastRun) error {
	if r.lock == nil {
		return errors.New("sessions: sweep already released")
	}
	last.Started = r.started
	if last.Finished.IsZero() {
		last.Finished = time.Now().UTC()
	}
	err := writeSweepJSON(filepath.Join(r.cache, "push.last-run.json"), last)
	err = errors.Join(err, r.lock.Close())
	r.lock = nil
	return err
}

func (r *SweepRun) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.lock == nil {
		return nil
	}
	err := r.lock.Close()
	r.lock = nil
	return err
}

// docs/implementation-rules/internal-capture.md#automatic-sweep
func ReadLastRun(cache string) (LastRun, error) {
	var last LastRun
	data, err := readSweepFile(filepath.Join(cache, "push.last-run.json"))
	if errors.Is(err, os.ErrNotExist) {
		return last, nil
	}
	if err != nil {
		return last, err
	}
	if err := json.Unmarshal(data, &last); err != nil {
		return LastRun{}, errors.New("sessions: invalid sweep run record")
	}
	return last, nil
}

func sweepDirectories(cache, dataDir string) (string, string, error) {
	if cache == "" || dataDir == "" {
		return "", "", errors.New("sessions: missing sweep directory")
	}
	cache, err := filepath.Abs(cache)
	if err != nil {
		return "", "", err
	}
	dataDir, err = filepath.Abs(dataDir)
	return cache, dataDir, err
}

func ensureSweepDir(cache string) error {
	dir := cache
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("sessions: unsafe sweep directory")
	}
	return os.Chmod(dir, 0o700)
}

func validateSweepFile(f *os.File, path string) error {
	opened, err := f.Stat()
	if err != nil {
		return err
	}
	current, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !opened.Mode().IsRegular() || !current.Mode().IsRegular() || !os.SameFile(opened, current) {
		return errors.New("sessions: unsafe sweep file")
	}
	return nil
}

func readSweepFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	if err := validateSweepFile(f, path); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(f, 4097))
	if len(data) > 4096 {
		return nil, errors.New("sessions: sweep record is too large")
	}
	return data, err
}

func writeSweepJSON(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return atomicSweepWrite(path, append(data, '\n'))
}

func atomicSweepWrite(path string, data []byte) error {
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return errors.New("sessions: unsafe sweep record")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".push-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, writeErr := f.Write(data)
	if err := errors.Join(writeErr, f.Chmod(0o600), f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
