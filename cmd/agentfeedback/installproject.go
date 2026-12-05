package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/agentfeedback/agentfeedback/v4/internal/harness"
)

type projectTarget struct {
	repo, file string
}

func findProject() (projectTarget, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return projectTarget{}, failErr("cannot read the working directory: "+oneLine(err.Error()), "run the command from inside the repository")
	}
	for d := cwd; ; d = filepath.Dir(d) {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			t := projectTarget{repo: d, file: filepath.Join(d, "AGENTS.md")}
			if _, err := os.Lstat(t.file); errors.Is(err, fs.ErrNotExist) {
				if _, err := os.Lstat(filepath.Join(d, "CLAUDE.md")); err == nil {
					t.file = filepath.Join(d, "CLAUDE.md")
				}
			}

			return t, nil
		}
		if filepath.Dir(d) == d {
			return projectTarget{}, failErr("no git repository contains "+cwd, "run agentfeedback install --project from inside the repository")
		}
	}
}

type projectCheck struct {
	Repo string `json:"repo"`
	File string `json:"file"`
	Rule string `json:"rule"`
}

func (t projectTarget) check() (projectCheck, error) {
	c := projectCheck{Repo: t.repo, File: t.file, Rule: harness.RuleMissing}
	want, err := harness.ProjectSection()
	if err != nil {
		return c, err
	}
	data, err := os.ReadFile(t.file)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return c, nil
	case err != nil:
		return c, failErr(fmt.Sprintf("cannot read %s: %s", t.file, oneLine(err.Error())), "fix the file, then run the command again")
	}
	c.Rule = harness.SectionState(t.file, data, want)

	return c, nil
}

type ruleCheckOutcome struct {
	Status    string              `json:"status"`
	Harnesses []harness.RuleCheck `json:"harnesses"`
	Project   *projectCheck       `json:"project,omitempty"`
	Warnings  []string            `json:"warnings,omitempty"`
}

func runInstallCheck(env harness.Env, pos []string, project, asJSON bool, stdout, stderr io.Writer) error {
	var warnings []string
	named := len(pos) > 0
	pos, skipped := resolveOpenCodeAlias(env, pos)
	if skipped {
		warnings = append(warnings, harness.OpenCodeUnknownVersion)
		fmt.Fprintf(stderr, "agentfeedback install: warning: %s\n", harness.OpenCodeUnknownVersion)
	}
	if named && len(pos) == 0 {
		// docs/implementation-rules/cmd-agentfeedback.md#install
		return printInstallOutcome(stdout, installOutcome{Warnings: warnings}, failErr(harness.OpenCodeUnknownVersion, "run agentfeedback install --check opencode-v1 or opencode-v2"))
	}
	canonicalHarnessNames(pos)
	var names []string
	if !named || slices.Contains(pos, "all") {
		recorded, err := env.Recorded()
		if err != nil {
			return printInstallOutcome(stdout, installOutcome{}, installErr(err))
		}
		for _, n := range harness.Names() {
			if env.Detect(n) != "no" || slices.Contains(recorded, n) || slices.Contains(pos, n) {
				names = append(names, n)
			}
		}
	} else {
		names = dedupe(pos)
	}
	checks, err := env.Check(names)
	if err != nil {
		return printInstallOutcome(stdout, installOutcome{}, installErr(err))
	}
	out := ruleCheckOutcome{Status: "current", Harnesses: checks, Warnings: warnings}
	if project {
		t, err := findProject()
		if err != nil {
			return printInstallOutcome(stdout, installOutcome{}, err)
		}
		pc, err := t.check()
		if err != nil {
			return printInstallOutcome(stdout, installOutcome{}, err)
		}
		out.Project = &pc
		if pc.Rule != harness.RuleCurrent {
			out.Status = "not_current"
		}
	}
	for _, c := range checks {
		if c.Rule == harness.RuleMissing || c.Rule == harness.RuleStale {
			out.Status = "not_current"
		}
	}
	if asJSON {
		if err := writeJSON(stdout, out); err != nil {
			return err
		}
	} else {
		tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "HARNESS\tFILE\tRULE")
		for _, c := range checks {
			file := c.File
			if file == "" {
				file = "-"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\n", c.Name, file, c.Rule)
		}
		if out.Project != nil {
			fmt.Fprintf(tw, "project\t%s\t%s\n", out.Project.File, out.Project.Rule)
		}
		if err := tw.Flush(); err != nil {
			return err
		}
	}
	if out.Status != "current" {
		return exitStatus(3)
	}

	return nil
}

func runInstallProject(uninstall, yes, dryRun bool, stdin io.Reader, stdout, stderr io.Writer) error {
	t, err := findProject()
	if err != nil {
		return printInstallOutcome(stdout, installOutcome{}, err)
	}
	text, err := harness.ProjectSection()
	if err != nil {
		return printInstallOutcome(stdout, installOutcome{}, err)
	}
	data, exists, err := readProjectFile(t.file)
	if err != nil {
		return printInstallOutcome(stdout, installOutcome{}, err)
	}
	var out []byte
	var se *harness.SectionError
	if uninstall {
		var found bool
		out, found, err = harness.RemoveSection(t.file, data, "\n"+text)
		if err == nil && !found {
			out = data
		}
	} else {
		out, _, err = harness.SetSection(t.file, data, text)
	}
	if errors.As(err, &se) {
		return printInstallOutcome(stdout, installOutcome{}, failErr(se.Error(), "leave at most one agentfeedback section with both its markers, then run the command again"))
	}
	if err != nil {
		return printInstallOutcome(stdout, installOutcome{}, err)
	}
	remove := uninstall && exists && len(out) == 0
	command := "install"
	status := "installed"
	if uninstall {
		status = "uninstalled"
	}
	if changed := !bytes.Equal(out, data) || (!exists && !uninstall); !changed {
		res := installOutcome{Status: "unchanged"}
		report(stderr, command, res, nil, false)

		return printInstallOutcome(stdout, res, nil)
	}
	res := installOutcome{Status: status, Changed: []string{t.file}}
	if dryRun {
		res.Status = "dry_run"
		report(stderr, command, res, nil, true)

		return printInstallOutcome(stdout, res, nil)
	}
	if !yes {
		if !isTerminal() {
			return printInstallOutcome(stdout, installOutcome{}, errProjectConfirm(t))
		}
		prompt := "Write the AgentFeedback pointer section into %s in %s? [y/N] "
		if uninstall {
			prompt = "Remove the AgentFeedback pointer section from %s in %s? [y/N] "
		}
		fmt.Fprintf(stderr, prompt, filepath.Base(t.file), t.repo)
		line, _ := bufio.NewReader(stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			return printInstallOutcome(stdout, installOutcome{}, failErr("not confirmed; "+t.file+" was not changed", "run the command again and answer y"))
		}
	}
	now, nowExists, err := readProjectFile(t.file)
	if err != nil {
		return printInstallOutcome(stdout, installOutcome{}, err)
	}
	if nowExists != exists || !bytes.Equal(now, data) {
		return printInstallOutcome(stdout, installOutcome{}, failErr(t.file+" changed while install --project ran", "run the command again"))
	}
	if remove {
		err = os.Remove(t.file)
		if err == nil {
			err = syncProjectDir(filepath.Dir(t.file))
		}
	} else {
		err = writeProjectFile(t.file, out)
	}
	if err != nil {
		return printInstallOutcome(stdout, installOutcome{}, failErr(fmt.Sprintf("cannot update %s: %s", t.file, oneLine(err.Error())), "fix or restore that file, then run the command again"))
	}
	report(stderr, command, res, nil, false)

	return printInstallOutcome(stdout, res, nil)
}

func errProjectConfirm(t projectTarget) error {
	return failErr("install --project changes "+t.file+" in "+t.repo+" only after confirmation, and stdin is not a terminal", "rerun with --yes to confirm")
}

func readProjectFile(path string) ([]byte, bool, error) {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, false, nil
	case err != nil:
		return nil, false, failErr(fmt.Sprintf("cannot read %s: %s", path, oneLine(err.Error())), "fix the file, then run the command again")
	case info.Mode()&fs.ModeSymlink != 0:
		return nil, false, failErr(path+" is a symbolic link; agentfeedback install --project edits only regular files", "replace the link with the file it points to, then run the command again")
	case !info.Mode().IsRegular():
		return nil, false, failErr(path+" is not a regular file; agentfeedback install --project edits only regular files", "replace it with a regular file, then run the command again")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false, failErr(fmt.Sprintf("cannot read %s: %s", path, oneLine(err.Error())), "fix the file, then run the command again")
	}

	return data, true, nil
}

func writeProjectFile(path string, data []byte) error {
	mode := fs.FileMode(0o644)
	if info, err := os.Lstat(path); err == nil {
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Chmod(mode)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}

	if err := os.Rename(name, path); err != nil {
		return err
	}

	return syncProjectDir(filepath.Dir(path))
}

var syncProjectDir = func(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	err = d.Sync()
	if cerr := d.Close(); err == nil {
		err = cerr
	}

	return err
}
