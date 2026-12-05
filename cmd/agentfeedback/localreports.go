package main

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/agentfeedback/agentfeedback/v4/internal/store"
)

type localReports struct {
	Count    int             `json:"count"`
	Command  string          `json:"command"`
	Migrated *migrateOutcome `json:"migrated,omitempty"`
}

func migrateLocalCommand(server string) string {
	return "agentfeedback migrate --local --to " + shellQuote(server) + " --to-key-from-stdin"
}

func shellQuote(s string) string {
	if s != "" && !strings.ContainsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune(":/._-", r))
	}) {
		return s
	}

	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func readOnlyDSN(path string) string {
	q := url.Values{}
	q.Set("mode", "ro")
	q.Add("_pragma", "busy_timeout(5000)")

	return store.FileURI(path, q)
}

// docs/implementation-rules/cmd-agentfeedback.md#start-up-pass-and-local-mode
func countLocalReports(getenv func(string) string) (int, error) {
	path, err := localDBPath(getenv)
	if err != nil {
		return 0, err
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return 0, nil
	} else if err != nil {
		return 0, err
	}
	db, err := sql.Open("sqlite", readOnlyDSN(path))
	if err != nil {
		return 0, err
	}
	defer func() { _ = db.Close() }()
	var n int
	if err := db.QueryRowContext(context.Background(), `SELECT count(*) FROM submissions WHERE kind <> 'install-check'`).Scan(&n); err != nil {
		return 0, fmt.Errorf("count the reports in %s: %w", path, err)
	}

	return n, nil
}

func askCopyLocal(n int, server string, in *bufio.Reader, stderr io.Writer) (bool, error) {
	fmt.Fprintf(stderr, "This machine's local database holds %d report(s). Copy them to %s now? [y/N] ", n, server)
	line, err := in.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, errInitAnswer(err)
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true, nil
	}

	return false, nil
}

func migrateLocalTo(server, key string, stderr io.Writer) *migrateOutcome {
	// docs/implementation-rules/cmd-agentfeedback.md#start-up-pass-and-local-mode
	prev := skipStartupPass
	skipStartupPass = true
	defer func() { skipStartupPass = prev }()
	var out bytes.Buffer
	err := runMigrate([]string{"--local", "--to", server, "--to-key-from-stdin"}, strings.NewReader(key+"\n"), &out, stderr)
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	for _, l := range lines[:len(lines)-1] {
		fmt.Fprintln(stderr, l)
	}
	var o migrateOutcome
	if jerr := json.Unmarshal([]byte(lines[len(lines)-1]), &o); jerr != nil || o.Outcome == "" {
		msg := "migrate printed no outcome"
		if err != nil {
			msg = err.Error()
		}
		o = migrateOutcome{Outcome: "error", Message: msg}
	}
	if err != nil && o.Outcome != "error" {
		o.Outcome, o.Message = "error", err.Error()
	}

	return &o
}

// docs/implementation-rules/cmd-agentfeedback.md#start-up-pass-and-local-mode
func doctorInitLocalReports(server string, stderr io.Writer) *localReports {
	n, err := countLocalReports(os.Getenv)
	if err != nil {
		fmt.Fprintf(stderr, "agentfeedback doctor: warning: the local reports could not be counted: %s\n", oneLine(err.Error()))

		return nil
	}
	if n == 0 {
		return nil
	}
	lr := &localReports{Count: n, Command: migrateLocalCommand(strings.TrimRight(server, "/"))}
	fmt.Fprintf(stderr, "agentfeedback doctor: this machine's local database holds %d report(s); they stay there; copy them with %s\n", n, lr.Command)

	return lr
}
