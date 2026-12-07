//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/agentfeedback/agentfeedback/v4/internal/capture"
	"github.com/agentfeedback/agentfeedback/v4/internal/sessions"
	"github.com/agentfeedback/agentfeedback/v4/internal/store"
	"github.com/agentfeedback/agentfeedback/v4/pkg/client"
)

func TestDetachedPushCooperatesAtLaunchDeadline(t *testing.T) {
	goldenWorld(t)
	t.Setenv(envURL, "http://127.0.0.1:1")
	t.Setenv(envAPIKey, testKey)
	cache, err := cacheDir(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	data, err := dataDir(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cache, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "push.pending"), []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	oldPush, oldExit, oldClock := sessionsPushPass, sweepExit, nowFunc
	t.Cleanup(func() { sessionsPushPass, sweepExit, nowFunc = oldPush, oldExit, oldClock })
	synctest.Test(t, func(t *testing.T) {
		defer closeLocal()
		nowFunc = time.Now
		deadline := nowFunc().Add(time.Minute)
		fd, err := syscall.Open(filepath.Join(cache, "push.lock"), syscall.O_RDWR|syscall.O_CREAT|syscall.O_EXCL, 0600)
		if err != nil {
			t.Fatal(err)
		}
		control := map[string]any{"handle": strconv.Itoa(fd), "token": "fixture", "started": nowFunc(), "deadline": deadline, "cache": cache, "data_dir": data, "pending": "test"}
		metadata, err := json.Marshal(control)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := syscall.Write(fd, metadata); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			t.Fatal(err)
		}
		t.Setenv("AGENTFEEDBACK_CAPTURE_SWEEP", string(metadata))
		called := false
		sessionsPushPass = func(ctx context.Context, _ *store.DB, _ *client.Client, _ sessions.Env, _ capture.PushOptions) ([]capture.PushResult, error) {
			at, ok := ctx.Deadline()
			if !ok || !at.Equal(deadline) {
				t.Fatalf("pass deadline %v, want %v", at, deadline)
			}
			called = true
			<-ctx.Done()
			return []capture.PushResult{{SessionKey: "one", Status: "deferred", Reason: "push_budget"}}, nil
		}
		sweepExit = func(code int) { t.Errorf("cooperative pass forced exit %d", code) }
		if err := runSessionsPush([]string{"--due", "--json"}, io.Discard, io.Discard); err != nil {
			t.Fatal(err)
		}
		last, err := capture.ReadLastRun(cache)
		if err != nil || !called || !last.Finished.Equal(deadline) || last.Deferred != 1 || last.Errors != 0 {
			t.Fatalf("command pass=%v summary=%+v err=%v", called, last, err)
		}
	})
}
