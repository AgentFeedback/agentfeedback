package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/agentfeedback/agentfeedback/v4/internal/capture"
	"github.com/agentfeedback/agentfeedback/v4/internal/detect"
	"github.com/agentfeedback/agentfeedback/v4/pkg/collect"
)

// docs/implementation-rules/cmd-agentfeedback.md#config-file
const (
	envURL     = "AGENT_FEEDBACK_URL"
	envAPIKey  = "AGENT_FEEDBACK_API_KEY"
	envMachine = "AGENT_FEEDBACK_MACHINE"
	envModel   = "AGENT_FEEDBACK_MODEL"
	envHarness = "AGENT_FEEDBACK_HARNESS"
)

const (
	sourceFlag   = "flag"
	sourceEnv    = "env"
	sourceConfig = "config"
)

// docs/implementation-rules/cmd-agentfeedback.md#config-file
type fileConfig struct {
	URL      string                `toml:"url"`
	APIKey   string                `toml:"api_key"`
	Machine  string                `toml:"machine"`
	Model    string                `toml:"model"`
	Harness  string                `toml:"harness"`
	Collect  collect.Policy        `toml:"collect"`
	Context  collect.ContextConfig `toml:"context"`
	Detect   detectConfig          `toml:"detect"`
	Sessions sessionsConfig        `toml:"sessions"`
}

type detectConfig struct {
	Nudge           *bool `toml:"nudge"`
	SameTool        int   `toml:"same_tool"`
	SameCommand     int   `toml:"same_command"`
	SessionFailures int   `toml:"session_failures"`
	IntervalMinutes int   `toml:"interval_minutes"`
	MaxPerSession   int   `toml:"max_per_session"`
}

func (d detectConfig) config() detect.Config {
	c := detect.Config{
		Nudge: true, SameTool: d.SameTool, SameCommand: d.SameCommand, SessionFailures: d.SessionFailures,
		IntervalMinutes: d.IntervalMinutes, MaxPerSession: d.MaxPerSession,
	}
	if d.Nudge != nil {
		c.Nudge = *d.Nudge
	}

	return c.Normalized()
}

type sessionsConfig struct {
	Quiet      *string `toml:"quiet"`
	PolicyTTL  *string `toml:"policy_ttl"`
	PushBatch  int     `toml:"push_batch"`
	PushBudget *string `toml:"push_budget"`
}

func (s sessionsConfig) validate() error {
	for _, setting := range []struct {
		key   string
		value *string
	}{
		{"quiet", s.Quiet},
		{"policy_ttl", s.PolicyTTL},
		{"push_budget", s.PushBudget},
	} {
		if setting.value != nil {
			if _, err := time.ParseDuration(*setting.value); err != nil {
				return fmt.Errorf("sessions.%s: want a duration: %w", setting.key, err)
			}
		}
	}
	return nil
}

func (s sessionsConfig) config() capture.Config {
	duration := func(value *string, fallback time.Duration) time.Duration {
		if value != nil {
			if d, err := time.ParseDuration(*value); err == nil && d > 0 {
				return d
			}
		}
		return fallback
	}
	batch := s.PushBatch
	if batch <= 0 {
		batch = 5
	}
	return capture.Config{
		Quiet:      duration(s.Quiet, capture.DefaultQuiet),
		PolicyTTL:  duration(s.PolicyTTL, 5*time.Minute),
		PushBatch:  batch,
		PushBudget: duration(s.PushBudget, capture.DefaultPushBudget),
	}
}

// docs/security.md#the-client-on-a-machine
type flagConfig struct {
	URL     string
	Machine string
	Model   string
	Harness string
}

type resolvedValue struct {
	Value  string `json:"value"`
	Source string `json:"source"`
}

type clientSettings struct {
	URL     resolvedValue
	APIKey  resolvedValue
	Machine resolvedValue
	Model   resolvedValue
	Harness resolvedValue
}

func resolveClient(flags flagConfig, getenv func(string) string, file fileConfig) clientSettings {
	pick := func(flagValue, envName, fileValue string) resolvedValue {
		switch {
		case flagValue != "":
			return resolvedValue{flagValue, sourceFlag}
		case getenv(envName) != "":
			return resolvedValue{getenv(envName), sourceEnv}
		case fileValue != "":
			return resolvedValue{fileValue, sourceConfig}
		}

		return resolvedValue{}
	}

	return clientSettings{
		URL:     pick(flags.URL, envURL, file.URL),
		APIKey:  pick("", envAPIKey, file.APIKey),
		Machine: pick(flags.Machine, envMachine, file.Machine),
		Model:   pick(flags.Model, envModel, file.Model),
		Harness: pick(flags.Harness, envHarness, file.Harness),
	}
}

func xdgDir(getenv func(string) string, env, fallback string) (string, error) {
	if d := getenv(env); d != "" && filepath.IsAbs(d) {
		return filepath.Join(d, "agentfeedback"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", errNoHome(err)
	}

	return filepath.Join(home, fallback, "agentfeedback"), nil
}

func configPath(getenv func(string) string) (string, error) {
	dir, err := xdgDir(getenv, "XDG_CONFIG_HOME", ".config")
	if err != nil {
		return "", err
	}

	return filepath.Join(dir, "config.toml"), nil
}

func cacheDir(getenv func(string) string) (string, error) {
	return xdgDir(getenv, "XDG_CACHE_HOME", ".cache")
}

func dataDir(getenv func(string) string) (string, error) {
	return xdgDir(getenv, "XDG_DATA_HOME", filepath.Join(".local", "share"))
}

func localDBPath(getenv func(string) string) (string, error) {
	dir, err := dataDir(getenv)
	if err != nil {
		return "", err
	}

	return filepath.Join(dir, "agentfeedback.db"), nil
}

func loadFileConfig(path string) (cfg fileConfig, exists bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return fileConfig{}, false, nil
	}
	if err != nil {
		return fileConfig{}, true, errConfigRead(path, err)
	}
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return fileConfig{}, true, errConfigInvalid(path, err)
	}
	if err := cfg.Sessions.validate(); err != nil {
		return fileConfig{}, true, errConfigInvalid(path, err)
	}

	return cfg, true, nil
}
