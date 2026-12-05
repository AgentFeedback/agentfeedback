package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/agentfeedback/agentfeedback/v4/internal/localmode"
	"github.com/agentfeedback/agentfeedback/v4/internal/store"
	"github.com/agentfeedback/agentfeedback/v4/pkg/client"
)

const (
	modeLocal  = "local"
	modeRemote = "remote"
)

// docs/implementation-rules/cmd-agentfeedback.md#start-up-pass-and-local-mode
type modeFlags struct {
	local  bool
	server string
}

func addModeFlags(fs *flag.FlagSet) *modeFlags {
	mf := &modeFlags{}
	fs.BoolVar(&mf.local, "local", false, "use the local database for this invocation even when a server URL is configured")
	fs.StringVar(&mf.server, "server", "", "server base URL for this invocation (overrides AGENT_FEEDBACK_URL and the config file)")

	return mf
}

type clientMode struct {
	Mode     string
	Database string
	Settings clientSettings
}

func resolveMode(mf modeFlags, getenv func(string) string) (clientMode, error) {
	path, err := configPath(getenv)
	if err != nil {
		return clientMode{}, err
	}
	file, _, err := loadFileConfig(path)
	if err != nil {
		return clientMode{}, err
	}

	return resolveModeFrom(mf, getenv, file)
}

func resolveModeFrom(mf modeFlags, getenv func(string) string, file fileConfig) (clientMode, error) {
	if mf.local && mf.server != "" {
		return clientMode{}, errModeBoth()
	}
	m := clientMode{Mode: modeRemote, Settings: resolveClient(flagConfig{URL: mf.server}, getenv, file)}
	if mf.local || m.Settings.URL.Value == "" {
		m.Mode = modeLocal
		var err error
		if m.Database, err = localDBPath(getenv); err != nil {
			return clientMode{}, err
		}
	}

	return m, nil
}

var localTarget *localmode.Target

var skipStartupPass bool

func closeLocal() {
	if localTarget != nil {
		_ = localTarget.Close()
		localTarget = nil
	}
}

// docs/implementation-rules/cmd-agentfeedback.md#start-up-pass-and-local-mode
func openLocalClient(m clientMode, getenv func(string) string, stderr io.Writer) (*client.Client, error) {
	slog.SetDefault(slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelError})))
	cache, err := cacheDir(getenv)
	if err != nil {
		return nil, err
	}
	data, err := dataDir(getenv)
	if err != nil {
		return nil, err
	}
	opened := false
	if localTarget == nil {
		t, err := localmode.Open(context.Background(), m.Database, clientVersion().Version, stderr)
		if err != nil {
			return nil, errLocalOpen(m.Database, err)
		}
		localTarget = t
		opened = true
	}
	cfg := client.Config{
		Transport: localTarget.Transport(),
		APIKey:    localmode.Key,
		DataDir:   data,
		CacheDir:  cache,
		Now:       nowFunc,
		Stderr:    stderr,
		Version:   clientVersion().Version,
	}
	if opened && !skipStartupPass {
		startupPass(cfg)
	}
	c, err := client.New(cfg)
	if err != nil {
		return nil, errClientSetup(err)
	}

	return c, nil
}

// docs/implementation-rules/cmd-agentfeedback.md#start-up-pass-and-local-mode
func startupPass(cfg client.Config) {
	cfg.Stderr = io.Discard
	c, err := client.New(cfg)
	if err != nil {
		return
	}
	if client.HasDueFor(cfg.DataDir, client.LocalDestination, nowFunc()) {
		c.Flush(context.Background())
	}
	inboxPass(context.Background(), c, cfg.DataDir)
}

func newAPIClient(getenv func(string) string, mf modeFlags, stderr io.Writer) (*client.Client, clientMode, error) {
	m, err := resolveMode(mf, getenv)
	if err != nil {
		return nil, m, err
	}
	if m.Mode == modeLocal {
		c, err := openLocalClient(m, getenv, stderr)

		return c, m, err
	}
	if m.Settings.APIKey.Value == "" {
		return nil, m, errKeyUnset()
	}
	cache, err := cacheDir(getenv)
	if err != nil {
		return nil, m, err
	}
	data, err := dataDir(getenv)
	if err != nil {
		return nil, m, err
	}
	c, err := client.New(client.Config{
		URL:      m.Settings.URL.Value,
		APIKey:   m.Settings.APIKey.Value,
		DataDir:  data,
		CacheDir: cache,
		Now:      nowFunc,
		Stderr:   stderr,
		Version:  clientVersion().Version,
	})
	if err != nil {
		return nil, m, errClientSetup(err)
	}
	if !skipStartupPass {
		triggerCaptureSweep(getenv, mf, time.Now().Add(100*time.Millisecond))
	}

	return c, m, nil
}

func apiClient(getenv func(string) string, mf modeFlags, stderr io.Writer) (*client.Client, error) {
	c, _, err := newAPIClient(getenv, mf, stderr)

	return c, err
}

func errModeBoth() error {
	return usageErr("--local and --server are both set", "pass one of them")
}

func errLocalOpen(path string, err error) error {
	next := "check the data directory is writable, or set AGENT_FEEDBACK_URL to use a server"
	if errors.Is(err, store.ErrSchemaTooNew) {
		next = "run the newest agentfeedback binary, which migrates the database on open; to downgrade, " +
			"run agentfeedback export > records.ndjson with the newest binary, then the older binary's import records.ndjson into a new database"
	}
	e := failErr(fmt.Sprintf("the local database %s cannot be opened: %s", path, oneLine(err.Error())), next)
	e.cause = &localOpenError{path: path, err: err}

	return e
}

type localOpenError struct {
	path string
	err  error
}

func (e *localOpenError) Error() string { return e.err.Error() }
func (e *localOpenError) Unwrap() error { return e.err }

const (
	reasonLocalBusy  = "local_database_busy"
	reasonLocalNewer = "local_database_newer"
)

// docs/implementation-rules/cmd-agentfeedback.md#start-up-pass-and-local-mode
func localOpenSpoolReason(err error) (reason, path string) {
	var lo *localOpenError
	if !errors.As(err, &lo) {
		return "", ""
	}
	switch {
	case errors.Is(lo.err, store.ErrForeignDatabase):
		return "", ""
	case errors.Is(lo.err, store.ErrSchemaTooNew):
		return reasonLocalNewer, lo.path
	case store.IsBusyCode(lo.err):
		return reasonLocalBusy, lo.path
	}

	return "", ""
}
