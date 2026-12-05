package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

const binaryVersionTimeout = 3 * time.Second

// docs/implementation-rules/cmd-agentfeedback.md#secrets-in-output
var binaryVersion = func(path string) string {
	fi, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "missing"
	}
	if err != nil || !fi.Mode().IsRegular() {
		return "unknown"
	}
	ctx, cancel := context.WithTimeout(context.Background(), binaryVersionTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "version", "--json")
	cmd.Stdin = nil
	cmd.WaitDelay = time.Second
	cmd.Env = withEnv(os.Environ(), map[string]string{envAPIKey: ""})
	out, err := cmd.Output()
	if err != nil {
		return "unknown"
	}
	var v struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(out, &v) != nil || v.Version == "" {
		return "unknown"
	}

	return v.Version
}

// docs/implementation-rules/cmd-agentfeedback.md#doctor
var pathBinary = func() (string, bool) {
	p, err := exec.LookPath("agentfeedback")
	if err != nil {
		return "", false
	}
	if _, err = filepath.EvalSymlinks(p); err != nil {
		return "", false
	}

	return filepath.Clean(p), true
}

// docs/implementation-rules/cmd-agentfeedback.md#doctor
func sameBinary(a, b string) bool {
	resolve := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}

		return filepath.Clean(p)
	}

	return resolve(a) == resolve(b)
}

// docs/implementation-rules/cmd-agentfeedback.md#doctor
func pathWarnings(bin string) []string {
	p, ok := pathBinary()
	if !ok {
		return []string{"no agentfeedback on PATH; the skill runs agentfeedback from PATH, so add " + filepath.Dir(bin) + " to PATH"}
	}
	if sameBinary(p, bin) {
		return nil
	}

	return []string{"the agentfeedback on PATH (" + p + ", version " + binaryVersion(p) + ") is not the one being wired (" +
		bin + ", version " + clientVersion().Version + "); agents run the PATH one and hooks this one, and the newer of the two " +
		"migrates the local database, after which the older one fails: keep one binary"}
}
