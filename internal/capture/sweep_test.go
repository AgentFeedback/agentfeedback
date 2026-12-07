//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly || windows

package capture

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/agentfeedback/agentfeedback/v4/internal/sessions"
	"github.com/agentfeedback/agentfeedback/v4/pkg/client"
)

func TestSweepChildProcess(t *testing.T) {
	if os.Getenv("AF_SWEEP_TEST_CHILD") != "1" {
		return
	}
	root := os.Getenv("AF_SWEEP_TEST_ROOT")
	fail := func(err error) {
		_ = os.WriteFile(filepath.Join(root, "error"), []byte(err.Error()), 0o600)
		os.Exit(91)
	}
	run, err := AcceptSweep(os.Getenv("AF_SWEEP_TEST_CACHE"), os.Getenv("AF_SWEEP_TEST_DATA"))
	if err != nil {
		fail(err)
	}
	if run == nil {
		fail(errors.New("child did not accept inherited ownership"))
	}
	active := filepath.Join(root, "active")
	f, err := os.OpenFile(active, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		fail(errors.New("overlapping child"))
	}
	_ = f.Close()
	launches, err := os.OpenFile(filepath.Join(root, "launches"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		fail(err)
	}
	_, err = launches.WriteString(strconv.Itoa(os.Getpid()) + "\n")
	_ = launches.Close()
	if err != nil {
		fail(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ready"), []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
		fail(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(root, "release")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			fail(errors.New("test child release deadline"))
		}
		time.Sleep(5 * time.Millisecond)
	}
	suspended := run.Deadline()
	err = run.Finish(LastRun{
		Finished: run.Started().Add(time.Second), Pushed: 2, Replayed: 3,
		Skipped: 4, Deferred: 5, Errors: 6, SuspendedUntil: &suspended,
	})
	if err != nil {
		fail(err)
	}
	_ = os.Remove(active)
	if err := os.WriteFile(filepath.Join(root, "finished"), []byte("done"), 0o600); err != nil {
		fail(err)
	}
	os.Exit(0)
}

type sweepFixture struct {
	t     *testing.T
	cache string
	data  string
	root  string
	now   time.Time
	opts  SweepOptions
}

func newSweepFixture(t *testing.T) *sweepFixture {
	t.Helper()
	f := &sweepFixture{
		t: t, cache: filepath.Join(t.TempDir(), "cache"), data: t.TempDir(),
		root: t.TempDir(), now: time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC),
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	f.opts = SweepOptions{
		Policy: Policy{
			State: Enabled, Enabled: true, Server: boundaryServer,
			OrgID: testOrg, Since: f.now.Add(-time.Hour), credentialFingerprint: "test-fingerprint",
		},
		Config:     Config{Quiet: 5 * time.Minute, PushBudget: time.Second, PushBatch: 2},
		Executable: executable, Args: []string{"-test.run=^TestSweepChildProcess$"},
		Clock: func() time.Time { return f.now },
	}
	f.opts.Env = f.childEnv(f.root)
	return f
}

func (f *sweepFixture) childEnv(root string) []string {
	f.t.Helper()
	env := append(os.Environ(), "AF_SWEEP_TEST_CHILD=1", "AF_SWEEP_TEST_ROOT="+root,
		"AF_SWEEP_TEST_CACHE="+f.cache, "AF_SWEEP_TEST_DATA="+f.data)
	f.t.Cleanup(func() {
		_ = os.WriteFile(filepath.Join(root, "release"), []byte("release"), 0o600)
	})
	return env
}

func waitSweep(t *testing.T, root string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !condition() {
		if data, err := os.ReadFile(filepath.Join(root, "error")); err == nil {
			t.Fatalf("detached child: %s", data)
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for detached child")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func sweepExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (f *sweepFixture) start() {
	f.t.Helper()
	if err := Sweep(f.cache, f.data, f.opts); err != nil {
		f.t.Fatal(err)
	}
	waitSweep(f.t, f.root, func() bool { return sweepExists(filepath.Join(f.root, "ready")) })
}

func (f *sweepFixture) finish() {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.root, "release"), []byte("release"), 0o600); err != nil {
		f.t.Fatal(err)
	}
	waitSweep(f.t, f.root, func() bool { return sweepExists(filepath.Join(f.root, "finished")) })
}

func TestSweepNonEnabledDoesNothing(t *testing.T) {
	f := newSweepFixture(t)
	for _, state := range []string{"", Disabled, Unsupported, Unauthorized, Suspended, Error, NotApplicable} {
		f.opts.Policy.State = state
		if err := Sweep(f.cache, f.data, f.opts); err != nil {
			t.Fatal(err)
		}
	}
	f.opts.Policy.State, f.opts.Policy.Enabled = Enabled, false
	if err := Sweep(f.cache, f.data, f.opts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.cache); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("non-enabled sweep touched cache: %v", err)
	}
	if sweepExists(filepath.Join(f.root, "ready")) {
		t.Fatal("non-enabled sweep spawned a child")
	}
}

func TestSweepDefaultsToRunningExecutable(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	f := newSweepFixture(t)
	f.opts.Executable = ""
	f.start()
	f.finish()
}

func TestSweepInheritedLockCoalescesConcurrentTriggers(t *testing.T) {
	f := newSweepFixture(t)
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for range 16 {
		wg.Go(func() { errs <- Sweep(f.cache, f.data, f.opts) })
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	waitSweep(t, f.root, func() bool { return sweepExists(filepath.Join(f.root, "ready")) })
	if sweepExists(filepath.Join(f.root, "finished")) {
		t.Fatal("child did not remain detached and running")
	}
	f.finish()
}

func TestSweepStaleRecoveryNeverStealsLiveLock(t *testing.T) {
	f := newSweepFixture(t)
	f.opts.Config.Quiet = time.Hour
	f.start()
	before, err := os.Stat(filepath.Join(f.cache, "push.lock"))
	if err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(f.opts.Config.PushBudget + time.Minute + time.Second)
	second := t.TempDir()
	f.opts.Env = f.childEnv(second)
	if err := Sweep(f.cache, f.data, f.opts); err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(100 * time.Millisecond)
	for time.Now().Before(until) {
		if sweepExists(filepath.Join(second, "ready")) {
			t.Fatal("stale timestamp bypassed live inherited ownership")
		}
		if data, err := os.ReadFile(filepath.Join(second, "error")); err == nil {
			t.Fatalf("unexpected second child: %s", data)
		}
		time.Sleep(5 * time.Millisecond)
	}
	after, err := os.Stat(filepath.Join(f.cache, "push.lock"))
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("stale lock inode was replaced: %v", err)
	}
	pidBytes, err := os.ReadFile(filepath.Join(f.root, "ready"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(string(pidBytes))
	if err != nil {
		t.Fatal(err)
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	if err := process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = process.Release()
	// docs/implementation-rules/internal-capture.md#automatic-sweep
	waitSweep(t, second, func() bool {
		if err := Sweep(f.cache, f.data, f.opts); err != nil {
			t.Fatal(err)
		}
		return sweepExists(filepath.Join(second, "ready"))
	})
	if err := os.WriteFile(filepath.Join(second, "release"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitSweep(t, second, func() bool { return sweepExists(filepath.Join(second, "finished")) })
}

func TestSweepInvalidStartRecoveryNeverStealsLiveLock(t *testing.T) {
	for _, tc := range []struct {
		name   string
		record string
	}{
		{"malformed JSON", `{"started":`},
		{"malformed timestamp", `{"started":"invalid"}`},
		{"missing timestamp", `{}`},
		{"zero timestamp", `{"started":"0001-01-01T00:00:00Z"}`},
		{"future timestamp", `{"started":"9999-12-31T23:59:59Z"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSweepFixture(t)
			f.opts.Config.Quiet = time.Hour
			f.start()
			lockPath := filepath.Join(f.cache, "push.lock")
			before, err := os.Stat(lockPath)
			if err != nil {
				t.Fatal(err)
			}
			startedPath := filepath.Join(f.cache, "push.last-started")
			if err := atomicSweepWrite(startedPath, []byte(tc.record)); err != nil {
				t.Fatal(err)
			}
			second := t.TempDir()
			f.opts.Env = f.childEnv(second)
			if err := Sweep(f.cache, f.data, f.opts); err != nil {
				t.Fatal(err)
			}
			until := time.Now().Add(100 * time.Millisecond)
			for time.Now().Before(until) {
				if sweepExists(filepath.Join(second, "ready")) {
					t.Fatal("invalid start bypassed live inherited ownership")
				}
				if data, err := os.ReadFile(filepath.Join(second, "error")); err == nil {
					t.Fatalf("unexpected second child: %s", data)
				}
				time.Sleep(5 * time.Millisecond)
			}
			f.finish()
			if err := Sweep(f.cache, f.data, f.opts); err != nil {
				t.Fatal(err)
			}
			waitSweep(t, second, func() bool { return sweepExists(filepath.Join(second, "ready")) })
			after, err := os.Stat(lockPath)
			if err != nil || !os.SameFile(before, after) {
				t.Fatalf("invalid start replaced lock inode: %v", err)
			}
			marker, err := readSweepFile(startedPath)
			var started sweepStart
			if err != nil || json.Unmarshal(marker, &started) != nil || !started.Started.Equal(f.now) {
				t.Fatalf("invalid start was not repaired: %s, %v", marker, err)
			}
			if err := os.WriteFile(filepath.Join(second, "release"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			waitSweep(t, second, func() bool { return sweepExists(filepath.Join(second, "finished")) })
		})
	}
}

func TestSweepPersistsOwnerOnlySummary(t *testing.T) {
	f := newSweepFixture(t)
	if last, err := ReadLastRun(f.cache); err != nil || !last.Started.IsZero() {
		t.Fatalf("missing summary = %+v, %v", last, err)
	}
	f.start()
	f.finish()
	last, err := ReadLastRun(f.cache)
	if err != nil {
		t.Fatal(err)
	}
	suspended := f.now.Add(2*f.opts.Config.Quiet + f.opts.Config.PushBudget)
	want := LastRun{
		Started: f.now, Finished: f.now.Add(time.Second), Pushed: 2,
		Replayed: 3, Skipped: 4, Deferred: 5, Errors: 6, SuspendedUntil: &suspended,
	}
	if !reflect.DeepEqual(last, want) {
		t.Fatalf("summary = %+v, want %+v", last, want)
	}
	for _, name := range []string{"push.lock", "push.last-started", "push.last-run.json"} {
		path := filepath.Join(f.cache, name)
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Errorf("%s permissions = %o", name, info.Mode().Perm())
		}
		if name != "push.lock" {
			data, err := os.ReadFile(path)
			if err != nil || !json.Valid(data) {
				t.Errorf("%s is not a complete JSON record: %q, %v", name, data, err)
			}
		}
	}
	info, err := os.Stat(f.cache)
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o700) {
		t.Fatalf("cache permissions = %v, %v", info, err)
	}
	entries, err := os.ReadDir(f.cache)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".push-") {
			t.Errorf("atomic write left temporary %s", entry.Name())
		}
	}
}

func TestSweepFailedStartDoesNotThrottle(t *testing.T) {
	f := newSweepFixture(t)
	f.opts.Executable = filepath.Join(t.TempDir(), "missing-agentfeedback")
	if err := Sweep(f.cache, f.data, f.opts); err == nil {
		t.Fatal("missing executable did not fail")
	}
	if _, err := os.Stat(filepath.Join(f.cache, "push.last-started")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed start retained throttle marker: %v", err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	f.opts.Executable = executable
	f.start()
	f.finish()
}

func TestAcceptSweepRejectsUninheritedMarker(t *testing.T) {
	t.Setenv(sweepControlEnv, "")
	if run, err := AcceptSweep("", ""); err != nil || run != nil {
		t.Fatalf("manual push acceptance = %v, %v", run, err)
	}
	t.Setenv(sweepControlEnv, `{"handle":"1","token":"fake","started":"2026-08-01T00:00:00Z"}`)
	if run, err := AcceptSweep(t.TempDir(), t.TempDir()); err == nil || run != nil {
		t.Fatalf("forged handoff acceptance = %v, %v", run, err)
	}
}

func TestSweepFinishFailureStillReleasesOwnership(t *testing.T) {
	f := newSweepFixture(t)
	if err := ensureSweepDir(f.cache); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(f.cache, "push.lock")
	lock, locked, err := openSweepLock(path)
	if err != nil || !locked {
		t.Fatalf("take lock = %v, %v", locked, err)
	}
	run := &SweepRun{lock: lock, cache: f.cache, started: f.now}
	if err := os.Mkdir(filepath.Join(f.cache, "push.last-run.json"), 0o700); err != nil {
		_ = run.Close()
		t.Fatal(err)
	}
	if err := run.Finish(LastRun{Finished: f.now.Add(time.Second)}); err == nil {
		t.Fatal("unsafe run record destination was accepted")
	}
	next, locked, err := openSweepLock(path)
	if err != nil || !locked {
		t.Fatalf("failed summary retained ownership: %v, %v", locked, err)
	}
	_ = next.Close()
	if err := run.Close(); err != nil {
		t.Fatalf("Close after Finish is not idempotent: %v", err)
	}
}

func newWatchedRun(t *testing.T, exit func(int)) *SweepRun {
	t.Helper()
	cache := t.TempDir()
	lock, held, err := openSweepLock(filepath.Join(cache, "push.lock"))
	if !held || err != nil {
		t.Fatalf("lock: %v %v", held, err)
	}
	run := &SweepRun{cache: cache, lock: lock, started: time.Now(), deadline: time.Now().Add(time.Second)}
	run.Watch(time.Now, exit)
	t.Cleanup(run.StopWatch)
	return run
}

type stalledScrubReader struct{ wait func() }

func (r stalledScrubReader) Read([]byte) (int, error) { r.wait(); return 0, io.EOF }

func TestSweepWatchdogStopsStalledPass(t *testing.T) {
	for _, stage := range []string{"enumeration", "scrubbing", "upload"} {
		t.Run(stage, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newPushFixture(t)
				f.basic("capture")
				exited := make(chan int, 1)
				run := newWatchedRun(t, func(code int) { exited <- code })
				run.StartPass()
				run.EndPass([]PushResult{{SessionKey: "earlier-ok", Status: "pushed"}, {SessionKey: "earlier-error", Status: "error"}}, nil)
				ctx, cancel := context.WithDeadline(context.Background(), run.Deadline())
				defer cancel()
				interrupted := false
				wait := func() {
					if interrupted {
						return
					}
					interrupted = true
					code := <-exited
					got, err := ReadLastRun(run.cache)
					if code != 1 || err != nil || got.Pushed != 1 || got.Errors != 1 || got.Deferred != 1 || !got.Finished.Equal(run.Deadline().Add(cooperativeGrace)) || ctx.Err() != context.DeadlineExceeded {
						t.Fatalf("exit %d summary %+v ctx=%v read=%v", code, got, ctx.Err(), err)
					}
					lock, held, err := openSweepLock(filepath.Join(run.cache, "push.lock"))
					if !held || err != nil {
						t.Fatalf("cutoff retained lock: %v %v", held, err)
					}
					if err := lock.Close(); err != nil {
						t.Fatal(err)
					}
					log, err := os.ReadFile(client.LogPath(run.cache))
					if err != nil || strings.Count(string(log), "\n") != 1 || !strings.Contains(string(log), "deadline: push_budget") || !strings.Contains(string(log), `"outcome":"error"`) {
						t.Fatalf("log %q: %v", log, err)
					}
				}
				run.StartPass()
				switch stage {
				case "enumeration":
					f.env.Open = func(path string) (io.ReadCloser, error) { wait(); return os.Open(path) }
					_, _ = sessions.CaptureCandidates(ctx, f.db, f.env, nil)
				case "scrubbing":
					_, _, _ = scrubTranscript(stalledScrubReader{wait}, maxEnvelope)
				case "upload":
					f.hook = func(req *http.Request, stage string) (*http.Response, error) {
						if stage == "begin" {
							wait()
							return nil, context.DeadlineExceeded
						}
						return nil, nil
					}
					_, _ = Push(ctx, f.db, f.client, f.env, f.options("claude-code:capture"))
				}
				if !interrupted {
					t.Fatal("pass did not reach blocked stage")
				}
			})
		})
	}
}

func TestSweepWatchdogRetainsReturnedError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		exited := make(chan int, 1)
		run := newWatchedRun(t, func(code int) { exited <- code })
		run.StartPass()
		run.EndPass(nil, errors.New("push failed"))
		if code := <-exited; code != 1 {
			t.Fatalf("fatal push exit=%d", code)
		}
		last, err := ReadLastRun(run.cache)
		if err != nil || last.Errors != 1 || last.Deferred != 0 {
			t.Fatalf("completed pass %+v %v", last, err)
		}
	})
}

func TestSweepNormalFinishDuringGraceStopsTimers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		exited := make(chan int, 2)
		run := newWatchedRun(t, func(code int) { exited <- code })
		run.StartPass()
		<-time.After(time.Until(run.Deadline()))
		run.EndPass([]PushResult{{SessionKey: "a", Status: "deferred", Reason: "push_budget"}}, nil)
		if err := run.Finish(run.Summary(nil, false)); err != nil {
			t.Fatal(err)
		}
		<-time.After(cooperativeGrace + finalizationGrace + time.Second)
		select {
		case code := <-exited:
			t.Fatalf("exit after normal finish: %d", code)
		default:
		}
		got, err := ReadLastRun(run.cache)
		if err != nil || !got.Finished.Equal(run.Deadline()) || got.Deferred != 1 {
			t.Fatalf("normal summary %+v %v", got, err)
		}
	})
}

func TestSweepWatchdogForcesExitDuringStalledLog(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := t.TempDir()
		lock, held, err := openSweepLock(filepath.Join(cache, "push.lock"))
		if !held || err != nil {
			t.Fatalf("lock: %v %v", held, err)
		}
		run := &SweepRun{cache: cache, lock: lock, started: time.Now(), deadline: time.Now().Add(time.Minute)}
		logging, release := make(chan struct{}), make(chan struct{})
		exited := make(chan int, 2)
		run.watch(time.Now, func(code int) { exited <- code }, func(string, client.Outcome, time.Time, io.Writer) { close(logging); <-release })
		defer run.StopWatch()
		defer close(release)
		<-logging
		if !time.Now().Equal(run.Deadline().Add(cooperativeGrace)) {
			t.Fatalf("log started at %v", time.Now())
		}
		if code := <-exited; code != 1 || !time.Now().Equal(run.Deadline().Add(cooperativeGrace+finalizationGrace)) {
			t.Fatalf("forced exit %d at %v", code, time.Now())
		}
	})
}
