package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDeliver(t *testing.T) {
	const problem = `{"error":"x","message":"no"}`
	for _, tc := range []struct {
		name        string
		status      int
		outcome     string
		retry, hold bool
		problem     bool
	}{
		{"created", http.StatusCreated, OutcomeSubmitted, false, false, false},
		{"duplicate", http.StatusOK, OutcomeDuplicate, false, false, false},
		{"mismatch", http.StatusConflict, OutcomeMismatch, false, false, true},
		{"rejected", http.StatusBadRequest, OutcomeRejected, false, false, true},
		{"busy", http.StatusServiceUnavailable, OutcomeError, true, false, false},
		{"wrong key", http.StatusUnauthorized, OutcomeError, false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.status == http.StatusCreated || tc.status == http.StatusOK {
					kind, key := sentHead(r)
					created(w, tc.status, 7, kind, key)

					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(problem))
			}))
			t.Cleanup(srv.Close)
			e := newTestEnv(t, srv.URL, srv.Client())

			d := e.c.Deliver(context.Background(), []byte(`{"kind":"friction","key":"k1","summary":"s"}`))
			if d.Outcome.Outcome != tc.outcome || d.Retry != tc.retry || d.Hold != tc.hold {
				t.Fatalf("delivery %+v", d)
			}
			if tc.outcome == OutcomeSubmitted && d.Outcome.ID != 7 {
				t.Fatalf("id %d", d.Outcome.ID)
			}
			if tc.problem && string(d.Problem) != problem {
				t.Fatalf("problem %q", d.Problem)
			}
			for _, p := range []string{SpoolDir(e.data), filepath.Join(e.data, "rejected"), LogPath(e.cache)} {
				if _, err := os.Lstat(p); !os.IsNotExist(err) {
					t.Fatalf("%s written (%v)", p, err)
				}
			}
			if e.stderr.Len() != 0 {
				t.Fatalf("stderr %q", e.stderr)
			}
		})
	}
}

func TestDeliver_ProblemCut(t *testing.T) {
	big := `{"error":"x","message":"` + strings.Repeat("a", 70<<10) + `"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(big))
	}))
	t.Cleanup(srv.Close)
	e := newTestEnv(t, srv.URL, srv.Client())
	d := e.c.Deliver(context.Background(), []byte(`{"kind":"friction","key":"k1","summary":"s"}`))
	if d.Outcome.Outcome != OutcomeRejected {
		t.Fatalf("delivery %+v", d.Outcome)
	}
	if len(d.Problem) != 65536 || string(d.Problem) != big[:65536] {
		t.Fatalf("problem %d bytes", len(d.Problem))
	}
}

func TestDeliver_SessionIDMarksFiled(t *testing.T) {
	var hits atomic.Int64
	e := newTestEnv(t, acceptingServer(t, &hits).URL, nil)
	d := e.c.Deliver(context.Background(), []byte(`{"kind":"friction","key":"k1","summary":"s","context":{"session_id":"inbox-s"}}`))
	if d.Outcome.Outcome != OutcomeSubmitted || d.Outcome.SessionID != "inbox-s" {
		t.Fatalf("delivery %+v", d.Outcome)
	}
	e.c.Log(d.Outcome)
	if _, err := os.Stat(FiledMarkerPath(e.cache, "inbox-s")); err != nil {
		t.Fatalf("marker: %v", err)
	}
}
