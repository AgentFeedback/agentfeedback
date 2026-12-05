package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/agentfeedback/agentfeedback/v4/internal/harness"
)

type manualStep struct {
	Harness   string `json:"harness"`
	SkillPath string `json:"skill_path"`
	// docs/implementation-rules/cmd-agentfeedback.md#install
	SkillCommand string     `json:"skill_command"`
	MCP          *manualMCP `json:"mcp,omitempty"`
	RuleCommand  string     `json:"rule_command"`
	Notes        []string   `json:"notes,omitempty"`
}

type manualMCP struct {
	File    string          `json:"file,omitempty"`
	Path    []string        `json:"path,omitempty"`
	Key     string          `json:"key,omitempty"`
	Value   json.RawMessage `json:"value,omitempty"`
	Text    string          `json:"text,omitempty"`
	Command string          `json:"command,omitempty"`
}

const ruleNote = "paste the output of the rule command into the harness's instruction file"

// docs/implementation-rules/cmd-agentfeedback.md#install
func manualSteps(command string, pos []string, serverFlag string, stderr io.Writer) (steps []manualStep, warnings []string) {
	env, err := harnessEnv()
	if err != nil {
		return nil, nil
	}
	named := len(pos) > 0
	pos, skipped := resolveOpenCodeAlias(env, pos)
	if skipped {
		warnings = append(warnings, harness.OpenCodeUnknownVersion)
	}
	canonicalHarnessNames(pos)
	names := pos
	if (!named && len(pos) == 0) || slices.Contains(pos, "all") {
		names = nil
		for _, n := range harness.Names() {
			if env.Detect(n) != "no" || slices.Contains(pos, n) {
				names = append(names, n)
			}
		}
	}
	names = dedupe(names)
	srv, _, srvErr := installServerNoPrompt(os.Getenv, env, serverFlag)
	bin, binErr := wiredExecutable(nil)
	var out []manualStep
	stdio := false
	for _, n := range names {
		s := manualStep{
			Harness:     n,
			SkillPath:   env.SkillPath(n),
			RuleCommand: "agentfeedback skill render agents-md",
		}
		if s.SkillPath == "" {
			_, reason := harness.Supports(n, harness.ModeCLI)
			s.Notes = append(s.Notes, reason)
		} else {
			var cmds []string
			for i, p := range env.SkillPaths(n) {
				cmds = append(cmds, "New-Item -ItemType Directory -Force -Path "+psQuote(filepath.Dir(p))+" | Out-Null; "+
					"[IO.File]::WriteAllText("+psQuote(p)+", (agentfeedback skill render skill-md | Out-String))")
				if i > 0 {
					s.Notes = append(s.Notes, "also "+filepath.Dir(p))
				}
			}
			s.SkillCommand = strings.Join(cmds, "; ")
		}
		mcpOK, mcpReason := harness.Supports(n, harness.ModeMCP)
		switch {
		case !mcpOK:
			s.Notes = append(s.Notes, mcpReason)
		case srvErr != nil:
			s.Notes = append(s.Notes, "the MCP entry cannot be computed: "+oneLine(srvErr.Error()))
		case (srv == "" || srv == serverLocal) && binErr != nil:
			s.Notes = append(s.Notes, "the MCP entry cannot be computed: "+oneLine(binErr.Error()))
		default:
			if srv == "" {
				srv = serverLocal
			}
			it, err := env.ManualMCP(n, srv, bin)
			if err != nil {
				s.Notes = append(s.Notes, "the MCP entry cannot be computed: "+oneLine(err.Error()))

				break
			}
			m := &manualMCP{File: it.File, Path: it.Path, Key: it.Key, Value: it.Value, Text: it.Text}
			if len(it.Args) > 0 {
				m.Command = harness.ClaudeCommand(it.Args)
			}
			s.MCP = m
			stdio = stdio || bin != ""
		}
		s.Notes = append(s.Notes, ruleNote)
		out = append(out, s)
	}
	printManualSteps(stderr, command, out)
	if stdio {
		warnings = append(warnings, pathWarnings(bin)...)
	}
	for _, w := range warnings {
		fmt.Fprintf(stderr, "agentfeedback %s: warning: %s\n", command, w)
	}

	return out, warnings
}

func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func printManualSteps(w io.Writer, command string, steps []manualStep) {
	prefix := "agentfeedback " + command + ": "
	if len(steps) == 0 {
		fmt.Fprintln(w, prefix+"no harness detected; name one to see how to wire it by hand")
	}
	for _, s := range steps {
		fmt.Fprintf(w, "%s%s: wire by hand:\n", prefix, s.Harness)
		if s.SkillCommand != "" {
			fmt.Fprintf(w, "  skill: %s\n", s.SkillCommand)
		}
		if m := s.MCP; m != nil {
			switch {
			case m.Command != "":
				fmt.Fprintf(w, "  mcp:   %s\n", m.Command)
			case m.Text != "":
				fmt.Fprintf(w, "  mcp:   add to %s:\n%s\n", m.File, strings.TrimRight(m.Text, "\n"))
			default:
				fmt.Fprintf(w, "  mcp:   in %s, set %s to %s\n", m.File, strings.Join(append(slices.Clone(m.Path), m.Key), "."), m.Value)
			}
		}
		fmt.Fprintf(w, "  rule:  %s\n", s.RuleCommand)
		for _, n := range s.Notes {
			fmt.Fprintf(w, "  note:  %s\n", n)
		}
	}
}
