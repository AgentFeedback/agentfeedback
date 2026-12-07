package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/agentfeedback/agentfeedback/v4/internal/capture"
	"github.com/agentfeedback/agentfeedback/v4/pkg/client"
)

var sweepExit = os.Exit
var sessionsPushPass = capture.Push

const sessionsPushSynopsis = "sessions push [<harness:id>...] [--due] [--since T] [--dry-run] [--limit N] [--json]"

func runSessionsPush(args []string, stdout, stderr io.Writer) (retErr error) {
	cache, err := cacheDir(os.Getenv)
	if err != nil {
		return err
	}
	data, err := dataDir(os.Getenv)
	if err != nil {
		return err
	}
	run, err := capture.AcceptSweep(cache, data)
	if err != nil {
		client.LogTo(cache, client.Outcome{Outcome: client.OutcomeError, Reason: "session sweep: handoff rejected"}, nowFunc(), io.Discard)
		return err
	}
	var results []capture.PushResult
	var suspendedUntil *time.Time
	finished := false
	ctx := context.Background()
	if run != nil {
		run.Watch(nowFunc, sweepExit)
		defer run.StopWatch()
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, run.Deadline())
		defer cancel()
		defer func() {
			last := run.Summary(suspendedUntil, retErr != nil)
			if !finished {
				if err := run.Finish(last); err != nil {
					retErr = errors.Join(retErr, err)
				}
			}
			outcome := client.Outcome{Outcome: client.OutcomeSubmitted, Reason: "session sweep completed"}
			if retErr != nil || last.Errors > 0 {
				outcome = client.Outcome{Outcome: client.OutcomeError, Reason: sweepFailureReason(results)}
			}
			client.LogTo(cache, outcome, nowFunc(), io.Discard)
		}()
	}
	fs := newFlagSet("sessions push")
	due := fs.Bool("due", false, "push eligible sessions, oldest first")
	since := fs.String("since", "", "explicitly replace the consent cutoff with this RFC 3339 or relative time")
	dryRun := fs.Bool("dry-run", false, "show scrubbed metadata and at most 2 KiB of preview; do not upload or mark pushed")
	limit := fs.Int("limit", 0, "maximum eligible sessions (0: sessions.push_batch)")
	asJSON := fs.Bool("json", false, "print one result per session as JSON")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "usage: agentfeedback %s\n", sessionsPushSynopsis)
		fs.PrintDefaults()
	}
	refs, err := parseInterleaved(fs, args, stderr)
	if err != nil {
		return errFlags("sessions push", err)
	}
	if (len(refs) == 0 && !*due) || (len(refs) > 0 && *due) {
		return usageErr("name sessions or pass --due, not both", "use agentfeedback "+sessionsPushSynopsis)
	}
	if *limit < 0 {
		return usageErr("--limit cannot be negative", "pass a positive limit or 0 for sessions.push_batch")
	}
	if err := checkRefs(refs); err != nil {
		return usageErr(err.Error(), "name a session as <harness>:<session id>")
	}
	if visited(fs)["since"] && strings.TrimSpace(*since) == "" {
		return usageErr("--since cannot be empty", "pass an RFC 3339 or relative time")
	}
	sinceTime, err := sinceTime(*since)
	if err != nil {
		return err
	}
	var pushErr error

	for {
		if run != nil {
			if err := run.Begin(ctx); err != nil {
				if errors.Is(err, context.DeadlineExceeded) {
					break
				}
				return err
			}
		}
		path, err := configPath(os.Getenv)
		if err != nil {
			return err
		}
		file, _, err := loadFileConfig(path)
		if err != nil {
			return err
		}
		mode, err := resolveModeFrom(modeFlags{}, os.Getenv, file)
		if err != nil {
			return err
		}
		if mode.Mode == modeLocal {
			return failErr("session push requires a remote server with session capture enabled", "configure the Cloud server and installation key")
		}
		if mode.Settings.APIKey.Value == "" {
			return failErr("session push requires an installation key", "configure the key, then run agentfeedback doctor")
		}
		// docs/implementation-rules/cmd-agentfeedback.md#sessions-commands
		c, err := client.New(client.Config{
			URL: mode.Settings.URL.Value, APIKey: mode.Settings.APIKey.Value,
			DataDir: data, CacheDir: cache, Now: nowFunc, Stderr: io.Discard,
			Version: clientVersion().Version,
		})
		if err != nil {
			return errClientSetup(err)
		}
		svc, err := newSessionsService(ctx, os.Getenv, stderr)
		if err != nil {
			return err
		}
		cfg := file.Sessions.config()
		if run != nil {
			run.StartPass()
		}
		pass, passErr := sessionsPushPass(ctx, svc.db, c, svc.env, capture.PushOptions{
			Policy: capture.Options{Server: mode.Settings.URL.Value, Quiet: cfg.Quiet, PolicyTTL: cfg.PolicyTTL, Now: nowFunc(), Clock: nowFunc},
			Config: cfg, Refs: refs, Since: sinceTime, Limit: *limit, DryRun: *dryRun,
			Machine: mode.Settings.Machine.Value, ClientVersion: clientVersion().Version, WithCwd: file.Context.Cwd, Drop: file.Context.Drop,
			Log: func(message string) {
				if run != nil {
					client.LogTo(cache, client.Outcome{Outcome: client.OutcomeSubmitted, Reason: "session sweep: " + message}, nowFunc(), io.Discard)
				} else {
					fmt.Fprintln(stderr, "agentfeedback sessions push: "+message)
				}
			},
		})
		if run != nil {
			run.EndPass(pass, passErr)
		}
		pushErr = passErr
		for _, result := range pass {
			replaced := false
			for i := range results {
				if results[i].SessionKey == result.SessionKey {
					results[i] = result
					replaced = true
					break
				}
			}
			if !replaced {
				results = append(results, result)
			}
		}
		if run != nil {
			suspendedUntil = nil
			readCtx, stopRead := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			policy, policyErr := capture.CachedPolicy(readCtx, svc.db, c, capture.Options{Server: mode.Settings.URL.Value, Quiet: cfg.Quiet, PolicyTTL: cfg.PolicyTTL, Now: nowFunc(), Clock: nowFunc})
			stopRead()
			if policyErr == nil && !policy.RetryAt.IsZero() {
				suspendedUntil = &policy.RetryAt
			}
		}
		if run == nil || pushErr != nil {
			break
		}
		retryAt := sweepRetryAt(pass, nowFunc(), cfg.Quiet)
		if suspendedUntil != nil || !retryAt.Before(run.Deadline()) || !nowFunc().Before(run.Deadline()) {
			finished = true
			if err := run.Finish(run.Summary(suspendedUntil, false)); err != nil {
				return err
			}
			break
		}
		again, err := run.Continue(run.Summary(suspendedUntil, false), retryAt)
		if !again {
			finished = true
		}
		if err != nil {
			return err
		}
		if !again {
			break
		}
	}
	if results == nil {
		results = []capture.PushResult{}
	}
	if *asJSON {
		err = writeJSON(stdout, results)
	} else {
		for _, result := range results {
			if _, err = fmt.Fprintf(stdout, "%s: %s (revision %s, %d bytes, %d parts)%s\n", result.Ref, result.Status, dash(result.Revision), result.Bytes, result.Parts, pushReason(result.Reason, result.Cause)); err != nil {
				break
			}
			if result.Preview != "" {
				if _, err = fmt.Fprintln(stdout, safe(result.Preview)); err != nil {
					break
				}
			}
		}
	}
	if err != nil {
		return err
	}
	if pushErr != nil {
		return pushErr
	}
	if len(refs) > 0 {
		for _, result := range results {
			if result.Status != "pushed" && result.Status != "replayed" && result.Status != "dry-run" {
				return failErr("a named session could not be pushed", "check the per-session outcomes and agentfeedback sessions status")
			}
		}
	}
	return nil
}

func sweepRetryAt(pass []capture.PushResult, now time.Time, quiet time.Duration) time.Time {
	var retryAt time.Time
	for _, result := range pass {
		if result.Status != "deferred" {
			continue
		}
		switch result.Reason {
		case "batch_limit":
			if retryAt.IsZero() {
				retryAt = now
			}
		case "not_quiet", "source_changed":
			retryAt = now.Add(quiet)
		}
	}
	return retryAt
}

func sweepFailureReason(results []capture.PushResult) string {
	counts := make(map[string]int)
	for _, result := range results {
		if result.Status == "error" {
			counts[result.Reason]++
		}
	}
	if len(counts) == 0 {
		return "session sweep failed"
	}
	var parts []string
	for _, reason := range slices.Sorted(maps.Keys(counts)) {
		parts = append(parts, fmt.Sprintf("%s %d", reason, counts[reason]))
	}
	return "session sweep failed: " + strings.Join(parts, ", ")
}

func pushReason(reason, cause string) string {
	if reason == "" {
		return ""
	}
	if cause != "" {
		return ": " + reason + " (" + cause + ")"
	}
	return ": " + reason
}
