package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agentfeedback/agentfeedback/v4/internal/capture"
	"github.com/agentfeedback/agentfeedback/v4/pkg/client"
)

func TestSweepFailureReason(t *testing.T) {
	results := []capture.PushResult{
		{Status: "error", Reason: "invalid_receipt", Ref: "private-session", Preview: "private transcript"},
		{Status: "deferred", Reason: "network_error"},
		{Status: "error", Reason: "http_400", Ref: "/private/path"},
		{Status: "error", Reason: "invalid_receipt"},
	}
	if got := sweepFailureReason(results); got != "session sweep failed: http_400 1, invalid_receipt 2" {
		t.Fatalf("unexpected failure reason %q", got)
	}
	if got := sweepFailureReason(nil); got != "session sweep failed" {
		t.Fatalf("unexpected run failure reason %q", got)
	}
}

func TestFinalHookDeliversAfterExit(t *testing.T) {
	for _, tc := range []struct {
		harness, event string
		invalidReceipt bool
	}{
		{"omp", "agent_end", false}, {"pi", "agent_settled", false}, {"codex", "Stop", false}, {"opencode-v1", "session.idle", false}, {"opencode-v2", "session.idle", false}, {"codex", "Stop", true},
	} {
		t.Run(tc.harness, func(t *testing.T) {
			home := goldenWorld(t)
			cwd := goldenStores[tc.harness](t, home)
			batch := 1
			if tc.invalidReceipt {
				batch = 10
			}
			t.Setenv(envMachine, "env-machine")
			writeClientConfig(t, fmt.Sprintf("machine = 'file-machine'\n[sessions]\nquiet = '300ms'\npush_batch = %d\npush_budget = '2s'\n", batch))
			var completed atomic.Int32
			var policies atomic.Int32
			srv := startServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.URL.Path == "/api/v1/openapi.json":
					fmt.Fprint(w, `{"paths":{"/api/v1/sessions/policy":{"get":{}},"/api/v1/sessions/uploads":{"post":{}},"/api/v1/sessions/uploads/{id}/parts/{part}":{"put":{}},"/api/v1/sessions/uploads/{id}/complete":{"post":{}}}}`)
				case r.URL.Path == "/api/v1/sessions/policy":
					policies.Add(1)
					fmt.Fprint(w, `{"org_id":"11111111-1111-4111-8111-111111111111","enabled":true,"notice_version":"1","max_part_bytes":10485760,"max_session_bytes":25165824,"incomplete_upload_ttl_seconds":86400}`)
				case r.URL.Path == "/api/v1/meta":
					fmt.Fprint(w, `{}`)
				case r.URL.Path == "/api/v1/sessions/uploads":
					var manifest struct{ Envelope struct{ Machine string } }
					if err := json.NewDecoder(r.Body).Decode(&manifest); err != nil || manifest.Envelope.Machine != "env-machine" {
						t.Errorf("upload machine = %q, decode error = %v", manifest.Envelope.Machine, err)
					}
					fmt.Fprintf(w, `{"id":"4f877165-f34c-4e5c-a27d-031427c07c69","expires_at":%q,"received_parts":[],"submission_id":null}`, time.Now().Add(time.Hour).Format(time.RFC3339Nano))
				case strings.Contains(r.URL.Path, "/parts/"):
					fmt.Fprint(w, `{"id":"4f877165-f34c-4e5c-a27d-031427c07c69","part":1}`)
				case strings.HasSuffix(r.URL.Path, "/complete"):
					completed.Add(1)
					if tc.invalidReceipt {
						fmt.Fprint(w, `{"submission":{"id":"private receipt text"},"warnings":[]}`)
						return
					}
					fmt.Fprint(w, `{"submission":{"id":9007199254740993,"uid":"82c6199d-8a9d-476d-b173-af04d731c198"},"warnings":[]}`)
				default:
					http.NotFound(w, r)
				}
			}))
			t.Setenv(envURL, srv.URL)
			t.Setenv(envAPIKey, testKey)
			nowFunc = func() time.Time { return time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC) }
			if _, err := capturePolicy(os.Getenv, modeFlags{}, fileConfig{}); err != nil {
				t.Fatal(err)
			}
			nowFunc = time.Now
			executable, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			payload, err := json.Marshal(map[string]any{"session_id": "final-event", "sessionID": "final-event", "cwd": cwd})
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(executable, "hook", tc.harness, tc.event)
			cmd.Env = append(os.Environ(), runMainEnv+"=1")
			cmd.Stdin = strings.NewReader(string(payload))
			start := time.Now()
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("hook: %v %s", err, output)
			}
			if time.Since(start) > 2*time.Second {
				t.Fatal("hook waited for delivery")
			}
			cache, err := cacheDir(os.Getenv)
			if err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(15 * time.Second)
			for {
				last, err := capture.ReadLastRun(cache)
				if err != nil {
					t.Fatal(err)
				}
				if !last.Finished.IsZero() {
					wantErrors := 0
					if tc.invalidReceipt {
						wantErrors = int(completed.Load())
					}
					if completed.Load() == 0 || last.Errors != wantErrors || last.Deferred != 0 || policies.Load() < 2 {
						log, _ := os.ReadFile(client.LogPath(cache))
						t.Fatalf("delivery: completed=%d policy=%d last=%+v log=%s", completed.Load(), policies.Load(), last, log)
					}
					if tc.invalidReceipt {
						log, err := os.ReadFile(client.LogPath(cache))
						if err != nil && !os.IsNotExist(err) {
							t.Fatal(err)
						}
						want := fmt.Sprintf(`"reason":"session sweep failed: invalid_receipt %d"`, wantErrors)
						if !strings.Contains(string(log), want) {
							if time.Now().After(deadline) {
								t.Fatalf("missing %s in %s", want, log)
							}
							time.Sleep(10 * time.Millisecond)
							continue
						}
					}
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("detached delivery did not finish")
				}
				time.Sleep(10 * time.Millisecond)
			}
			if tc.harness == "codex" && !tc.invalidReceipt {
				t.Setenv("XDG_DATA_HOME", t.TempDir())
				before := completed.Load()
				explicit := runCLI(t, "", "sessions", "push", "--due", "--since", "2020-01-01T00:00:00Z", "--json")
				if explicit.code != 0 || completed.Load() <= before {
					t.Fatalf("explicit push: %+v", explicit)
				}
			}
		})
	}
}

func TestSweepRecheckTiming(t *testing.T) {
	now := time.Unix(100, 0)
	quiet := 5 * time.Minute
	for _, tc := range []struct {
		reasons []string
		want    time.Time
	}{
		{[]string{"batch_limit"}, now},
		{[]string{"source_changed", "batch_limit"}, now.Add(quiet)},
		{[]string{"batch_limit", "not_quiet"}, now.Add(quiet)},
		{[]string{"push_budget"}, time.Time{}},
	} {
		var pass []capture.PushResult
		for _, reason := range tc.reasons {
			pass = append(pass, capture.PushResult{Status: "deferred", Reason: reason})
		}
		if got := sweepRetryAt(pass, now, quiet); !got.Equal(tc.want) {
			t.Errorf("%v: got %v want %v", tc.reasons, got, tc.want)
		}
	}
}
