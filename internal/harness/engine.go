package harness

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
)

const BackupSuffix = ".agentfeedback-backup"

const claudeTimeout = 30 * time.Second

type Item struct {
	Kind        string          `json:"kind"`
	Role        string          `json:"role"`
	File        string          `json:"file,omitempty"`
	Path        []string        `json:"path,omitempty"`
	Key         string          `json:"key,omitempty"`
	Value       json.RawMessage `json:"value,omitempty"`
	Text        string          `json:"text,omitempty"`
	SHA256      string          `json:"sha256,omitempty"`
	CreatedFrom int             `json:"created_from,omitempty"`
	Args        []string        `json:"args,omitempty"`
	URL         string          `json:"url,omitempty"`
	Stdio       []string        `json:"stdio,omitempty"`

	content []byte
}

func (a Item) same(b Item) bool {
	return a.Kind == b.Kind && a.Role == b.Role && a.File == b.File && slices.Equal(a.Path, b.Path) &&
		a.Key == b.Key && bytes.Equal(a.Value, b.Value) && a.bare() == b.bare() &&
		a.SHA256 == b.SHA256 && slices.Equal(a.Args, b.Args) && a.URL == b.URL && slices.Equal(a.Stdio, b.Stdio)
}

func (a Item) bare() string {
	if a.Kind == KindManagedSection {
		return strings.TrimLeft(a.Text, "\n")
	}

	return strings.TrimPrefix(a.Text, "\n")
}

type HarnessRecord struct {
	Mode     string `json:"mode"`
	Reminder bool   `json:"reminder"`
	Docs     bool   `json:"docs"`
	Triage   bool   `json:"triage"`
	Binary   string `json:"binary,omitempty"`
	Items    []Item `json:"items"`
}

type FileRecord struct {
	Created      bool   `json:"created"`
	Backup       string `json:"backup"`
	BackupSHA256 string `json:"backup_sha256,omitempty"`
	SHA256After  string `json:"sha256_after"`
	Diverged     bool   `json:"diverged,omitempty"`
}

type Manifest struct {
	Version            int                       `json:"version"`
	Server             string                    `json:"server"`
	Binary             string                    `json:"binary"`
	CodexHome          string                    `json:"codex_home,omitempty"`
	ClaudeConfigDir    string                    `json:"claude_config_dir,omitempty"`
	ClaudeConfigDirSet bool                      `json:"claude_config_dir_set,omitempty"`
	GeminiCLIHome      string                    `json:"gemini_cli_home,omitempty"`
	CopilotHome        string                    `json:"copilot_home,omitempty"`
	Harnesses          map[string]*HarnessRecord `json:"harnesses"`
	Files              map[string]*FileRecord    `json:"files"`
	DirsCreated        []string                  `json:"dirs_created"`
}

func newManifest() *Manifest {
	return &Manifest{Version: 1, Harnesses: map[string]*HarnessRecord{}, Files: map[string]*FileRecord{}}
}

func (m *Manifest) clone() *Manifest {
	data, _ := json.Marshal(m)
	c := newManifest()
	_ = json.Unmarshal(data, c)
	if c.Harnesses == nil {
		c.Harnesses = map[string]*HarnessRecord{}
	}
	if c.Files == nil {
		c.Files = map[string]*FileRecord{}
	}

	return c
}

func (m *Manifest) encode() []byte {
	data, _ := json.MarshalIndent(m, "", "  ")

	return append(data, '\n')
}

func LoadManifest(path string) (m *Manifest, raw []byte, err error) {
	raw, err = os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return newManifest(), nil, nil
	}
	if err != nil {
		return nil, nil, &FileError{Path: path, Err: err}
	}
	m = newManifest()
	if err := json.Unmarshal(raw, m); err != nil || m.Version != 1 {
		if err == nil {
			err = fmt.Errorf("version %d is not 1", m.Version)
		}

		return nil, nil, &Refusal{
			Problem: fmt.Sprintf("the install manifest %s is not readable: %v", path, err),
			Next:    "restore it from a backup, or remove it and undo the wiring by hand",
		}
	}
	if m.Harnesses == nil {
		m.Harnesses = map[string]*HarnessRecord{}
	}
	if m.Files == nil {
		m.Files = map[string]*FileRecord{}
	}
	if old := m.Harnesses["opencode"]; old != nil {
		if current := m.Harnesses["opencode-v1"]; current != nil {
			// docs/implementation-rules/internal-harness.md#manifest-compatibility
			if old.Mode != current.Mode || old.Binary != current.Binary || old.Reminder != current.Reminder || old.Docs != current.Docs || old.Triage != current.Triage {
				return nil, nil, &Refusal{Problem: "conflicting opencode and opencode-v1 install records", Next: "restore a manifest with one OpenCode V1 record"}
			}
			for _, item := range old.Items {
				found := false
				for _, existing := range current.Items {
					found = found || existing.same(item)
				}
				if !found {
					current.Items = append(current.Items, item)
				}
			}
		} else {
			m.Harnesses["opencode-v1"] = old
		}
		delete(m.Harnesses, "opencode")
	}
	for _, rec := range m.Harnesses {
		if rec != nil && rec.Mode == ModeCLI && rec.Binary == "" {
			rec.Binary = m.Binary
		}
	}

	return m, raw, nil
}

type Refusal struct{ Problem, Next string }

func (r *Refusal) Error() string { return r.Problem + "; " + r.Next + "." }

type FileError struct {
	Path string
	Err  error
}

func (e *FileError) Error() string { return e.Path + ": " + e.Err.Error() }
func (e *FileError) Unwrap() error { return e.Err }

func editErr(path string, err error) error {
	var dup *DuplicateKeyError
	var r *Refusal
	if errors.As(err, &r) {
		return err
	}
	if errors.As(err, &dup) {
		return &Refusal{
			Problem: fmt.Sprintf("%s has the key %s twice in one object", path, dup.Key),
			Next:    "fix the file, then run install again",
		}
	}

	return &FileError{Path: path, Err: err}
}

func sha(b []byte) string {
	s := sha256.Sum256(b)

	return hex.EncodeToString(s[:])
}

type fileState struct {
	path         string
	exists       bool
	orig         []byte
	mode         fs.FileMode
	cur          []byte
	present      bool
	target       string
	planned      bool
	backupNew    bool
	backupDelete string
	owner        string
	adopted      bool
}

func (f *fileState) dest() string {
	if f.target != "" {
		return f.target
	}

	return f.path
}

func (f *fileState) changed() bool {
	return f.exists != f.present || !bytes.Equal(f.orig, f.cur)
}

type step struct {
	name   string
	first  [][]string
	files  []string
	record *HarnessRecord
}

type plan struct {
	env   Env
	man   *Manifest
	files map[string]*fileState
	owned map[string]bool
	steps []*step
	notes map[string][]string
	kept  []string
	adopt map[string][]string
}

func (p *plan) load(path string) (*fileState, error) {
	if f, ok := p.files[path]; ok {
		return f, nil
	}
	f := &fileState{path: path, mode: 0o644}
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, &FileError{Path: path, Err: err}
	case info.Mode()&fs.ModeSymlink != 0:
		if !p.env.configFiles()[path] {
			return nil, p.symlinkRefusal(path)
		}
		if err := p.loadLinked(f); err != nil {
			return nil, err
		}
	case !info.Mode().IsRegular():
		return nil, &Refusal{Problem: path + " is not a regular file", Next: "replace it with a regular file or remove it"}
	default:
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, &FileError{Path: path, Err: err}
		}
		f.exists, f.orig, f.mode = true, data, info.Mode().Perm()
	}
	f.cur, f.present, f.planned = bytes.Clone(f.orig), f.exists, true
	dest := filepath.Clean(f.dest())
	for _, other := range sortedKeys(p.files) {
		o := p.files[other]
		if filepath.Clean(o.dest()) != dest {
			continue
		}
		problem := path + " and " + other + " are the same file " + dest
		if f.target != "" && o.target != "" {
			problem = path + " and " + other + " both link to " + dest
		}

		return nil, &Refusal{Problem: problem, Next: "wire one of the two harnesses by hand, or give each its own file"}
	}
	p.files[path] = f

	return f, nil
}

func (p *plan) loadLinked(f *fileState) error {
	target, err := filepath.EvalSymlinks(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		dest, _ := os.Readlink(f.path)

		return &Refusal{Problem: f.path + " is a symbolic link to " + dest + ", which does not exist", Next: "create the target or remove the link"}
	}
	if err != nil {
		return &FileError{Path: f.path, Err: err}
	}
	info, err := os.Stat(target)
	if err != nil {
		return &FileError{Path: f.path, Err: err}
	}
	if !info.Mode().IsRegular() {
		return &Refusal{Problem: f.path + " is a symbolic link to " + target + ", which is not a regular file", Next: "point the link at a regular file or remove it"}
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return &FileError{Path: f.path, Err: err}
	}
	f.exists, f.orig, f.mode, f.target = true, data, info.Mode().Perm(), target

	return nil
}

func isLink(path string) bool {
	info, err := os.Lstat(path)

	return err == nil && info.Mode()&fs.ModeSymlink != 0
}

func (p *plan) symlinkRefusal(path string) error {
	next := "wire this harness by hand from the table in docs/harnesses.md, or replace the link with the file it points to"
	switch filepath.Base(path) {
	case "SKILL.md", "agentfeedback", "agentfeedback-docs", TriageDir, "agentfeedback.js", "agentfeedback.ts", "agentfeedback.json":
		next = "remove it, then run agentfeedback install again"
	}
	if p.env.skillRootOf(path) != "" {
		next = "remove it, then run agentfeedback install again"
	}

	return &Refusal{Problem: path + " is a symbolic link; agentfeedback install edits only regular files", Next: next}
}

func (p *plan) touch(s *step, f *fileState) {
	if f.owner == "" {
		f.owner = s.name
		s.files = append(s.files, f.path)
	}
}

func foreign(path, what string) error {
	return &Refusal{
		Problem: fmt.Sprintf("%s already holds %s, which agentfeedback install did not write", path, what),
		Next:    "remove or rename it, then run agentfeedback install again",
	}
}

func (p *plan) present(it Item) (bool, error) {
	if it.Kind == KindClaudeMCP {
		known, entry, exists := p.claudeEntry()

		return !known || (exists && entry.is(it)), nil
	}
	if it.Kind == KindSkillFile && p.env.symlinkedAncestor(it.File) != "" {
		return false, nil
	}
	f, err := p.load(it.File)
	if err != nil || !f.present {
		return false, err
	}
	switch it.Kind {
	case KindSkillFile, KindPluginFile:
		return true, nil
	case KindJSONMember:
		v, err := GetMember(f.cur, it.Path, it.Key)
		if err != nil {
			return false, editErr(it.File, err)
		}

		return v != nil, nil
	case KindJSONElem:
		ok, err := HasElement(f.cur, it.Path, it.Value)
		if err != nil {
			return false, editErr(it.File, err)
		}

		return ok, nil
	case KindTOMLBlock:
		return bytes.Contains(f.cur, []byte(it.bare())), nil
	case KindManagedSection:
		return SectionState(it.File, f.cur, it.bare()) == RuleCurrent, nil
	}

	return false, nil
}

var claudeRemoveArgs = []string{"mcp", "remove", "agentfeedback", "--scope", "user"}

type claudeMCP struct {
	URL     string   `json:"url"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

// docs/implementation-rules/internal-harness.md#manifest-compatibility
func (c claudeMCP) is(it Item) bool {
	switch {
	case it.URL != "":
		return c.URL == it.URL
	case len(it.Stdio) > 0:
		return c.URL == "" && slices.Equal(append([]string{c.Command}, c.Args...), it.Stdio)
	}

	return true
}

func (c claudeMCP) describe() string {
	switch {
	case c.URL != "":
		return "points at " + c.URL
	case c.Command != "":
		return "runs " + strings.Join(append([]string{c.Command}, c.Args...), " ")
	}

	return "has neither a url nor a command"
}

// docs/implementation-rules/internal-harness.md#run-ordering
func (p *plan) claudeEntry() (known bool, entry claudeMCP, exists bool) {
	data, err := os.ReadFile(p.env.claudeJSON())
	if err != nil {
		return false, entry, false
	}
	v, err := GetMember(data, []string{"mcpServers"}, "agentfeedback")
	if err != nil {
		return false, entry, false
	}
	if v == nil {
		return true, entry, false
	}
	_ = json.Unmarshal(Standard(v), &entry)

	return true, entry, true
}

const claudeManual = "remove the Claude Code MCP entry by hand with claude mcp remove agentfeedback --scope user"

// docs/implementation-rules/internal-harness.md#run-ordering
func (p *plan) claudeForeign() error {
	if known, _, _ := p.claudeEntry(); !known {
		return nil
	}
	path := p.env.claudeJSON()
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	if v, err := GetMember(data, []string{"mcpServers"}, "agentfeedback"); err == nil && v != nil {
		return &Refusal{
			Problem: "Claude Code already has an MCP server named agentfeedback in " + path + ", which agentfeedback install did not add",
			Next:    "remove it with claude mcp remove agentfeedback --scope user, then run agentfeedback install again",
		}
	}

	return nil
}

func (p *plan) remove(s *step, it Item, uninstall bool) error {
	if it.Kind == KindClaudeMCP {
		known, entry, exists := p.claudeEntry()
		switch {
		case known && !exists:
			if uninstall {
				p.notes[s.name] = append(p.notes[s.name], "the Claude Code MCP entry agentfeedback was already removed")
			}

			return nil
		case known && !entry.is(it):
			added := "at the URL"
			if it.URL == "" {
				added = "the entry"
			}
			if !uninstall {
				return &Refusal{
					Problem: "Claude Code's MCP server agentfeedback " + entry.describe() + ", not " + added + " agentfeedback install added",
					Next:    "remove it with claude mcp remove agentfeedback --scope user, then run agentfeedback install again",
				}
			}
			p.notes[s.name] = append(p.notes[s.name], "Claude Code's MCP server agentfeedback "+entry.describe()+", not "+added+" install added; it is left in place")

			return nil
		}
		if uninstall {
			if _, err := p.env.LookPath("claude"); err != nil {
				p.notes[s.name] = append(p.notes[s.name], "claude is not on PATH; "+claudeManual)

				return nil
			}
		}
		// docs/implementation-rules/internal-harness.md#run-ordering
		s.first = append(s.first, claudeRemoveArgs)

		return nil
	}
	if it.Kind == KindPluginFile && uninstall && isLink(it.File) {
		p.notes[s.name] = append(p.notes[s.name], it.File+" is a symbolic link; it is left in place")

		return nil
	}
	if it.Kind == KindSkillFile {
		if link := p.env.symlinkedAncestor(it.File); link != "" {
			if !uninstall {
				return p.symlinkRefusal(link)
			}
			p.notes[s.name] = append(p.notes[s.name], link+" is a symbolic link; "+it.File+" is left in place")

			return nil
		}
	}
	if it.Kind == KindManagedSection && p.sharedSection(s.name, it.File) {
		return nil
	}
	f, err := p.load(it.File)
	if err != nil {
		return err
	}
	if !f.present {
		return nil
	}
	if it.Kind == KindManagedSection {
		return p.removeSection(s, f, it, uninstall)
	}
	if it.Kind == KindJSONMember {
		changed, err := memberChanged(f.cur, it)
		var dup *DuplicateKeyError
		switch {
		case uninstall && errors.As(err, &dup):
			p.notes[s.name] = append(p.notes[s.name], fmt.Sprintf("%s has the key %s twice in one object; it is left as it is", it.File, dup.Key))
			p.touch(s, f)

			return nil
		case err != nil:
			return editErr(it.File, err)
		case changed && !uninstall:
			return &Refusal{
				Problem: fmt.Sprintf("%s: %s.%s was changed since install", it.File, strings.Join(it.Path, "."), it.Key),
				Next:    "move your changes elsewhere and remove the entry, then run agentfeedback install again",
			}
		case changed:
			p.notes[s.name] = append(p.notes[s.name], fmt.Sprintf("%s: %s.%s was changed since install and is left in place", it.File, strings.Join(it.Path, "."), it.Key))
			p.touch(s, f)

			return nil
		}
	}
	var out []byte
	switch it.Kind {
	case KindSkillFile, KindPluginFile:
		if sha(f.cur) != it.SHA256 {
			if !uninstall {
				return &Refusal{
					Problem: fmt.Sprintf("%s was modified since install", it.File),
					Next:    "move your changes elsewhere and remove the file, then run agentfeedback install again",
				}
			}
			p.notes[s.name] = append(p.notes[s.name], it.File+" was modified since install and is left in place")

			return nil
		}
		p.touch(s, f)
		f.cur, f.present = nil, false

		return nil
	case KindJSONMember:
		out, err = RemoveMember(f.cur, it.Path, it.Key, it.CreatedFrom)
	case KindJSONElem:
		out, err = RemoveElement(f.cur, it.Path, it.Value, it.CreatedFrom)
	case KindTOMLBlock:
		out, err = tomlRemove(it.File, f.cur, it.Text)
	}
	var dup *DuplicateKeyError
	if uninstall && errors.As(err, &dup) {
		p.notes[s.name] = append(p.notes[s.name], fmt.Sprintf("%s has the key %s twice in one object; it is left as it is", it.File, dup.Key))
		p.touch(s, f)

		return nil
	}
	if err != nil {
		return editErr(it.File, err)
	}
	if !bytes.Equal(out, f.cur) {
		p.touch(s, f)
		f.cur = out
	}

	return nil
}

func (p *plan) sharedSection(name, file string) bool {
	for _, h := range sortedKeys(p.man.Harnesses) {
		if h == name || p.man.Harnesses[h] == nil {
			continue
		}
		if slices.ContainsFunc(p.man.Harnesses[h].Items, func(o Item) bool { return o.Kind == KindManagedSection && o.File == file }) {
			return true
		}
	}

	return false
}

func (p *plan) removeSection(s *step, f *fileState, it Item, uninstall bool) error {
	out, found, err := RemoveSection(it.File, f.cur, it.Text)
	var se *SectionError
	switch {
	case errors.As(err, &se) && uninstall:
		p.notes[s.name] = append(p.notes[s.name], se.Error()+"; it is left as it is")
		p.touch(s, f)

		return nil
	case errors.As(err, &se):
		return sectionRefusal(se)
	case err != nil:
		return err
	}
	if found && !bytes.Equal(out, f.cur) {
		p.touch(s, f)
		f.cur = out
	}

	return nil
}

func sectionRefusal(se *SectionError) error {
	return &Refusal{Problem: se.Error(), Next: "leave at most one agentfeedback section with both its markers, then run agentfeedback install again"}
}

func (p *plan) recordedSep(file string) string {
	for _, h := range sortedKeys(p.man.Harnesses) {
		if p.man.Harnesses[h] == nil {
			continue
		}
		for _, o := range p.man.Harnesses[h].Items {
			if o.Kind == KindManagedSection && o.File == file {
				return o.Text[:len(o.Text)-len(o.bare())]
			}
		}
	}

	return ""
}

func memberChanged(doc []byte, it Item) (bool, error) {
	v, err := GetMember(doc, it.Path, it.Key)
	if err != nil || v == nil {
		return false, err
	}
	got, err := compact(v)
	if err != nil {
		return true, nil
	}
	want, err := compact(it.Value)
	if err != nil {
		return true, nil
	}

	return !bytes.Equal(got, want), nil
}

func (p *plan) add(s *step, it *Item) error {
	if it.Kind == KindClaudeMCP {
		if _, err := p.env.LookPath("claude"); err != nil {
			return &Refusal{Problem: "claude is not on PATH, so the Claude Code MCP entry cannot be added", Next: "install Claude Code or add it to PATH, then run agentfeedback install again"}
		}
		if !slices.ContainsFunc(s.first, func(c []string) bool { return slices.Equal(c, claudeRemoveArgs) }) {
			if err := p.claudeForeign(); err != nil {
				return err
			}
		}
		s.first = append(s.first, it.Args)

		return nil
	}
	f, err := p.load(it.File)
	if err != nil {
		return err
	}
	switch it.Kind {
	case KindSkillFile, KindPluginFile:
		dir := it.File
		what := "a file named " + filepath.Base(it.File)
		ours := p.owned[it.File] || adoptable(f, *it)
		if it.Kind == KindSkillFile {
			dir = p.skillRoot(s.name, it.File)
			what = "an " + filepath.Base(dir) + " skill directory"
			if link := p.env.symlinkedAncestor(it.File); link != "" {
				return p.symlinkRefusal(link)
			}
			ours = p.ownsBelow(dir) || p.adopt[dir] != nil
		}
		if _, err := os.Lstat(dir); err == nil && !ours && !p.ourEmptyDir(dir) {
			return foreign(dir, what)
		}
		if f.present && !p.owned[it.File] {
			if !adoptable(f, *it) {
				return foreign(it.File, what)
			}
			f.adopted = true
			p.touch(s, f)

			return nil
		}
		p.touch(s, f)
		f.cur, f.present = bytes.Clone(it.content), true

		return nil
	case KindManagedSection:
		doc := f.cur
		if !f.present {
			doc = nil
		}
		bare := it.bare()
		out, inserted, err := SetSection(it.File, doc, bare)
		var se *SectionError
		if errors.As(err, &se) {
			return sectionRefusal(se)
		}
		if err != nil {
			return err
		}
		it.Text = inserted
		if inserted == bare && len(doc) > 0 {
			it.Text = p.recordedSep(it.File) + bare
		}
		if !f.present || !bytes.Equal(out, f.cur) {
			p.touch(s, f)
			f.cur, f.present = out, true
		}

		return nil
	case KindTOMLBlock:
		if f.present {
			bad, err := tomlForeign(it.File, f.cur)
			if err != nil {
				return editErr(it.File, err)
			}
			if bad {
				return foreign(it.File, "an [mcp_servers.agentfeedback] table")
			}
		}
		out, inserted, err := tomlAppend(f.cur, it.Text)
		if err != nil {
			return editErr(it.File, err)
		}
		it.Text = inserted
		p.touch(s, f)
		f.cur, f.present = out, true

		return nil
	}
	doc := f.cur
	if !f.present {
		doc = []byte("{}\n")
		if strings.HasSuffix(it.File, filepath.Join(".cursor", "hooks.json")) {
			doc = []byte("{\n  \"version\": 1\n}\n")
		}
	}
	var out []byte
	var from int
	switch it.Kind {
	case KindJSONMember:
		v, err := GetMember(doc, it.Path, it.Key)
		if err != nil {
			return editErr(it.File, err)
		}
		if v != nil {
			return foreign(it.File, "an "+strings.Join(append(slices.Clone(it.Path), it.Key), ".")+" entry")
		}
		out, from, err = InsertMember(doc, it.Path, it.Key, it.Value)
		if err != nil {
			return editErr(it.File, err)
		}
	case KindJSONElem:
		ok, err := HasElement(doc, it.Path, it.Value)
		if err != nil {
			return editErr(it.File, err)
		}
		if ok {
			return foreign(it.File, "the hook "+string(it.Value)+" under "+strings.Join(it.Path, "."))
		}
		out, from, err = AppendElement(doc, it.Path, it.Value)
		if err != nil {
			return editErr(it.File, err)
		}
	}
	it.CreatedFrom = from
	p.touch(s, f)
	f.cur, f.present = out, true

	return nil
}

func (p *plan) skillRoot(harness, file string) string {
	for _, skills := range p.env.skillDirs(harness) {
		rel, err := filepath.Rel(skills, file)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		first, _, _ := strings.Cut(rel, string(filepath.Separator))

		return filepath.Join(skills, first)
	}

	return filepath.Dir(file)
}

func (e Env) skillRootOf(path string) string {
	sep := string(filepath.Separator)
	for _, a := range registry {
		for _, skills := range a.SkillDirs(e) {
			if rel, ok := strings.CutPrefix(path, skills+sep); ok && rel != "" {
				first, _, _ := strings.Cut(rel, sep)

				return filepath.Join(skills, first)
			}
		}
	}

	return ""
}

func (e Env) symlinkedAncestor(file string) string {
	root := e.skillRootOf(file)
	if root == "" {
		root = filepath.Dir(file)
	}
	for d := filepath.Dir(file); ; d = filepath.Dir(d) {
		if info, err := os.Lstat(d); err == nil && info.Mode()&fs.ModeSymlink != 0 {
			return d
		}
		if d == root || filepath.Dir(d) == d {
			return ""
		}
	}
}

func adoptable(f *fileState, it Item) bool {
	return f.exists && f.present && f.target == "" && bytes.Equal(f.orig, f.cur) && bytes.Equal(f.cur, it.content)
}

func (p *plan) ownsBelow(dir string) bool {
	for f := range p.owned {
		if strings.HasPrefix(f, dir+string(filepath.Separator)) {
			return true
		}
	}

	return false
}

func (p *plan) externalNow(dir string) bool {
	if _, err := os.Lstat(dir); err != nil || p.ownsBelow(dir) {
		return false
	}
	for _, h := range p.man.Harnesses {
		for _, it := range h.Items {
			if strings.HasPrefix(it.File, dir+string(filepath.Separator)) {
				return false
			}
		}
	}

	return !slices.Contains(p.man.DirsCreated, dir)
}

func (p *plan) ourEmptyDir(dir string) bool {
	if !slices.Contains(p.man.DirsCreated, dir) {
		return false
	}
	entries, err := os.ReadDir(dir)

	return err == nil && len(entries) == 0
}

func newPlan(env Env, man *Manifest) *plan {
	p := &plan{env: env, man: man.clone(), files: map[string]*fileState{}, owned: map[string]bool{}, notes: map[string][]string{}, adopt: map[string][]string{}}
	for _, h := range man.Harnesses {
		for _, it := range h.Items {
			if it.File != "" {
				p.owned[it.File] = true
			}
		}
	}

	return p
}

func (p *plan) install(name string, o Options) error {
	s := &step{name: name}
	p.steps = append(p.steps, s)
	d, err := p.desired(name, o)
	if err != nil {
		return err
	}
	p.notes[name] = append(p.notes[name], d.notes...)
	old := p.man.Harnesses[name]
	final := make([]Item, len(d.items))
	kept := make([]bool, len(d.items))
	if old != nil {
		for _, it := range old.Items {
			i := slices.IndexFunc(d.items, func(w Item) bool { return w.same(it) })
			ok := false
			if i >= 0 && !kept[i] {
				if ok, err = p.present(it); err != nil {
					return err
				}
			}
			// docs/harnesses.md#how-install-edits-records-and-refuses
			if ok && (it.Kind == KindSkillFile || it.Kind == KindPluginFile) {
				if f, _ := p.load(it.File); sha(f.cur) != it.SHA256 {
					return p.remove(s, it, false)
				}
			}
			if ok && it.Kind == KindJSONMember {
				f, _ := p.load(it.File)
				if changed, err := memberChanged(f.cur, it); err != nil || changed {
					if err != nil {
						return editErr(it.File, err)
					}

					return p.remove(s, it, false)
				}
			}
			if ok {
				kept[i], final[i] = true, it

				continue
			}
			if it.Kind == KindManagedSection && slices.ContainsFunc(d.items, func(w Item) bool { return w.Kind == KindManagedSection && w.File == it.File }) {
				continue
			}
			if err := p.remove(s, it, false); err != nil {
				return err
			}
		}
	}
	for i := range d.items {
		if kept[i] {
			continue
		}
		it := d.items[i]
		if err := p.add(s, &it); err != nil {
			return err
		}
		final[i] = it
	}
	s.record = &HarnessRecord{Mode: o.Mode, Reminder: o.Reminder && o.Mode == ModeCLI && !o.NoHooks, Docs: o.Docs, Triage: o.Triage, Items: final}
	if o.Mode == ModeCLI || o.stdio() {
		s.record.Binary = o.Binary
	}
	p.man.Harnesses[name] = s.record

	return nil
}

func (p *plan) uninstall(name string) error {
	old := p.man.Harnesses[name]
	if old == nil {
		p.notes[name] = append(p.notes[name], name+" is not in the install manifest; nothing to remove")

		return nil
	}
	s := &step{name: name}
	p.steps = append(p.steps, s)
	for _, it := range old.Items {
		if err := p.remove(s, it, true); err != nil {
			return err
		}
	}
	// docs/implementation-rules/internal-harness.md#run-ordering
	for _, it := range old.Items {
		if it.File == "" || p.man.Files[it.File] == nil {
			continue
		}
		if (it.Kind == KindSkillFile && p.env.symlinkedAncestor(it.File) != "") || (it.Kind == KindPluginFile && isLink(it.File)) {
			delete(p.man.Files, it.File)

			continue
		}
		f, err := p.load(it.File)
		if err != nil {
			return err
		}
		p.touch(s, f)
	}
	delete(p.man.Harnesses, name)

	return nil
}

func (p *plan) finalize() error {
	paths := make([]string, 0, len(p.files))
	for path, f := range p.files {
		if f.owner != "" {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	for _, path := range paths {
		f := p.files[path]
		remaining := false
		for _, h := range p.man.Harnesses {
			for _, it := range h.Items {
				remaining = remaining || it.File == path
			}
		}
		rec := p.man.Files[path]
		if !remaining {
			if rec == nil {
				continue
			}
			if err := p.settle(f, rec); err != nil {
				return err
			}
			delete(p.man.Files, path)

			continue
		}
		fresh := rec == nil
		if fresh {
			rec = &FileRecord{Created: !f.exists || f.adopted}
			if f.exists && !f.adopted {
				rec.Backup = path + BackupSuffix
				rec.BackupSHA256 = sha(f.orig)
				f.backupNew = true
				if _, err := os.Lstat(rec.Backup); err == nil {
					data, rerr := os.ReadFile(rec.Backup)
					if rerr != nil || !bytes.Equal(data, f.orig) {
						return &Refusal{
							Problem: rec.Backup + " already exists and the install manifest does not record it",
							Next:    "move it away, then run agentfeedback install again",
						}
					}
					f.backupNew = false
				}
			}
			p.man.Files[path] = rec
		} else if f.exists && sha(f.orig) != rec.SHA256After && f.changed() {
			rec.Diverged = true
		}
		// docs/implementation-rules/internal-harness.md#run-ordering
		if fresh || f.changed() {
			rec.SHA256After = sha(f.cur)
		}
	}

	return nil
}

func (p *plan) settle(f *fileState, rec *FileRecord) error {
	owner := f.owner
	if !f.exists || sha(f.orig) != rec.SHA256After || rec.Diverged {
		p.keepBackup(f, rec)

		return nil
	}
	if rec.Created && f.target != "" {
		p.notes[owner] = append(p.notes[owner], f.path+" is now a symbolic link; only the agentfeedback entries were removed")

		return nil
	}
	if rec.Created {
		f.cur, f.present = nil, false

		return nil
	}
	data, err := os.ReadFile(rec.Backup)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		p.notes[owner] = append(p.notes[owner], fmt.Sprintf("the backup %s is missing, so %s only had the agentfeedback entries removed", rec.Backup, f.path))
	case err != nil:
		return &FileError{Path: rec.Backup, Err: err}
	case rec.BackupSHA256 != "" && sha(data) != rec.BackupSHA256:
		p.notes[owner] = append(p.notes[owner], fmt.Sprintf("the backup %s is not the copy install took, so %s only had the agentfeedback entries removed and the backup is kept", rec.Backup, f.path))
		p.keepBackup(f, rec)
	default:
		f.cur, f.present = data, true
		f.backupDelete = rec.Backup
	}

	return nil
}

func (p *plan) keepBackup(f *fileState, rec *FileRecord) {
	if rec.Backup == "" {
		return
	}
	data, err := os.ReadFile(rec.Backup)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err == nil && f.present && bytes.Equal(data, f.cur):
		f.backupDelete = rec.Backup
	default:
		p.kept = append(p.kept, rec.Backup)
	}
}

type Request struct {
	Harnesses []string
	Options   Options
	Uninstall bool
	DryRun    bool
}

type HarnessStatus struct {
	Name          string    `json:"name"`
	Detected      string    `json:"detected,omitempty"`
	Mode          string    `json:"mode"`
	Skill         string    `json:"skill"`
	MCP           string    `json:"mcp"`
	Hook          string    `json:"hook"`
	Reminder      string    `json:"reminder"`
	Docs          string    `json:"docs"`
	Triage        string    `json:"triage"`
	Rule          string    `json:"rule"`
	Binary        string    `json:"binary,omitempty"`
	BinaryVersion string    `json:"binary_version,omitempty"`
	Verification  *Verified `json:"verification,omitempty"`
	Notes         []string  `json:"notes,omitempty"`
	Problems      []string  `json:"problems,omitempty"`
}

type Result struct {
	Status    string
	Harnesses []HarnessStatus
	Changed   []string
	Backups   []string
	Commands  []string
}

func (e Env) Run(req Request) (Result, error) {
	wanted := make([]string, 0, len(req.Harnesses))
	for _, name := range req.Harnesses {
		name = CanonicalName(name)
		// docs/implementation-rules/internal-harness.md#run-ordering
		if !req.Uninstall {
			var key string
			switch name {
			case "claude-code":
				key = "CLAUDE_CONFIG_DIR"
			case "codex":
				key = "CODEX_HOME"
			}
			if key != "" {
				if value := e.Getenv(key); value != "" && !filepath.IsAbs(value) {
					return Result{}, &Refusal{
						Problem: key + " is relative",
						Next:    "set " + key + " to an absolute path or unset it, then run install again",
					}
				}
			}
		}
		if !slices.Contains(wanted, name) {
			wanted = append(wanted, name)
		}
	}
	req.Harnesses = wanted
	mpath := e.ManifestPath()
	man, raw, err := LoadManifest(mpath)
	if err != nil {
		return Result{}, err
	}
	e, located := e.withRecorded(man)
	if err := e.validateManifest(man, mpath); err != nil {
		return Result{}, err
	}
	p := newPlan(e, man)
	replaced := map[string]string{}
	for name, n := range located {
		if slices.Contains(req.Harnesses, name) {
			p.notes[name] = append(p.notes[name], n)
		}
	}
	if !req.Uninstall && slices.Contains(req.Harnesses, "opencode-v1") && slices.Contains(req.Harnesses, "opencode-v2") {
		return Result{}, &Refusal{Problem: "opencode-v1 and opencode-v2 share one configuration directory", Next: "install one of them"}
	}
	for _, name := range req.Harnesses {
		if req.Uninstall {
			err = p.uninstall(name)
		} else {
			// docs/implementation-rules/internal-harness.md#skill-directories-and-status
			if other := openCodeOther(name); other != "" && p.man.Harnesses[other] != nil {
				if err := p.uninstall(other); err != nil {
					return Result{}, err
				}
				p.notes[name] = append(p.notes[name], "replaced the "+other+" wiring (OpenCode V1 and V2 share "+e.opencodeDir()+")")
				replaced[name] = other
			}
			err = p.install(name, req.Options)
		}
		if err != nil {
			return Result{}, err
		}
	}
	if !req.Uninstall {
		p.man.Server, p.man.Binary = req.Options.Server, req.Options.Binary
	}
	if err := p.finalize(); err != nil {
		return Result{}, err
	}
	for name, other := range replaced {
		p.notes[name] = append(p.notes[name], p.notes[other]...)
	}
	e.recordLocations(p.man)
	p.order()

	res := Result{Backups: slices.Clone(p.kept)}
	newRaw := p.man.encode()
	manifestGone := len(p.man.Harnesses) == 0
	manifestChanged := (manifestGone && raw != nil) || (!manifestGone && !bytes.Equal(newRaw, raw))
	for _, s := range p.steps {
		for _, c := range s.first {
			res.Commands = append(res.Commands, ClaudeCommand(c))
		}
		for _, path := range s.files {
			f := p.files[path]
			if f.changed() {
				res.Changed = append(res.Changed, path)
			}
			if f.backupNew {
				res.Backups = append(res.Backups, path+BackupSuffix)
			}
		}
	}
	if manifestChanged {
		res.Changed = append(res.Changed, mpath)
	}
	nothing := len(res.Changed) == 0 && len(res.Commands) == 0
	switch {
	case req.DryRun:
		res.Status = "dry_run"
	case nothing:
		res.Status = "unchanged"
	case req.Uninstall:
		res.Status = "uninstalled"
	default:
		res.Status = "installed"
	}
	if req.DryRun || nothing {
		res.Harnesses = p.statuses(req.Harnesses)

		return res, nil
	}

	w := &written{}
	if err := e.apply(p, man.clone(), mpath, req, w); err != nil {
		if raw == nil && w.manifest && len(w.changed) == 0 && len(w.backups) == 0 {
			if os.Remove(mpath) == nil {
				w.manifest = false
				for i := len(w.firstDirs) - 1; i >= 0; i-- {
					_ = os.Remove(w.firstDirs[i])
				}
			}
		}
		res.Status = "error"
		res.Changed, res.Backups = w.changed, w.backups
		if w.manifest {
			res.Changed = append(res.Changed, mpath)
		}

		return res, err
	}
	res.Harnesses = p.statuses(req.Harnesses)

	return res, nil
}

func openCodeOther(name string) string {
	switch name {
	case "opencode-v1":
		return "opencode-v2"
	case "opencode-v2":
		return "opencode-v1"
	}

	return ""
}

// docs/implementation-rules/internal-harness.md#run-ordering
func (p *plan) order() {
	sort.SliceStable(p.steps, func(i, j int) bool {
		return len(p.steps[i].first) > 0 && len(p.steps[j].first) == 0
	})
}

type written struct {
	changed   []string
	backups   []string
	manifest  bool
	firstDirs []string
}

func ClaudeCommand(args []string) string {
	return "claude " + strings.Join(quoteArgs(args), " ")
}

func quoteArgs(args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		if strings.ContainsAny(a, " \"'{}$") {
			a = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
		out[i] = a
	}

	return out
}

func (e Env) runClaude(args []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), claudeTimeout)
	defer cancel()
	dir := ""
	if e.claudeSet() {
		dir = e.claudeDir()
	}

	return e.Exec(ctx, map[string]string{"CLAUDE_CONFIG_DIR": dir}, "claude", args...)
}

func (e Env) apply(p *plan, applied *Manifest, mpath string, req Request, w *written) error {
	commit := func() error {
		p.env.recordLocations(applied)
		if len(applied.Harnesses) == 0 {
			if err := os.Remove(mpath); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return &FileError{Path: mpath, Err: err}
			}
			w.manifest = true

			return nil
		}
		created, err := writeManifest(mpath, applied)
		applied.DirsCreated = append(applied.DirsCreated, created...)
		if err == nil && len(created) > 0 {
			_, err = writeManifest(mpath, applied)
		}
		if err == nil {
			w.manifest = true
		}

		return err
	}
	if !req.Uninstall {
		applied.Server, applied.Binary = p.man.Server, p.man.Binary
	}
	before := len(applied.DirsCreated)
	p.env.recordLocations(applied)
	err := writeFirst(mpath, applied)
	w.firstDirs = slices.Clone(applied.DirsCreated[before:])
	if err != nil {
		return err
	}
	w.manifest = true
	for _, s := range p.steps {
		var oldItems, finalItems []Item
		rec := applied.Harnesses[s.name]
		if rec != nil {
			oldItems = slices.Clone(rec.Items)
			rec = &HarnessRecord{Mode: rec.Mode, Reminder: rec.Reminder, Docs: rec.Docs, Triage: rec.Triage, Binary: rec.Binary, Items: slices.Clone(rec.Items)}
		} else if s.record != nil {
			rec = &HarnessRecord{Mode: s.record.Mode, Reminder: s.record.Reminder, Docs: s.record.Docs, Triage: s.record.Triage, Binary: s.record.Binary}
		} else {
			rec = &HarnessRecord{}
		}
		if s.record != nil {
			finalItems = s.record.Items
		}
		has := func(list []Item, it Item) bool { return slices.ContainsFunc(list, it.same) }
		var removed, added []Item
		for _, it := range oldItems {
			if !has(finalItems, it) {
				removed = append(removed, it)
			}
		}
		for _, it := range finalItems {
			if !has(oldItems, it) {
				added = append(added, it)
			}
		}
		update := func(drop, add func(Item) bool) error {
			for _, it := range removed {
				if drop(it) {
					if i := slices.IndexFunc(rec.Items, it.same); i >= 0 {
						rec.Items = slices.Delete(rec.Items, i, i+1)
					}
				}
			}
			for _, it := range added {
				if add(it) && !has(rec.Items, it) {
					rec.Items = append(rec.Items, it)
				}
			}
			applied.Harnesses[s.name] = rec

			return commit()
		}
		for _, c := range s.first {
			out, err := p.env.runClaude(c)
			if err != nil {
				if !req.Uninstall || !slices.Equal(c, claudeRemoveArgs) {
					if bytes.Contains(bytes.ToLower(out), []byte("already exists")) {
						return &Refusal{
							Problem: "Claude Code already has an MCP server named agentfeedback, which agentfeedback install did not add",
							Next:    "remove it with claude mcp remove agentfeedback --scope user, then run agentfeedback install again",
						}
					}

					return fmt.Errorf("claude %s failed: %v: %s", strings.Join(c[:2], " "), err, strings.TrimSpace(string(out)))
				}
				p.notes[s.name] = append(p.notes[s.name], "claude mcp remove failed ("+strings.TrimSpace(string(out))+"); "+claudeManual)
			}
			isRemove := slices.Equal(c, claudeRemoveArgs)
			if err := update(
				func(it Item) bool { return isRemove && it.Kind == KindClaudeMCP },
				func(it Item) bool { return !isRemove && it.Kind == KindClaudeMCP && slices.Equal(it.Args, c) },
			); err != nil {
				return err
			}
		}
		for _, path := range s.files {
			f := p.files[path]
			if f.changed() || f.backupNew {
				if err := changedSince(f); err != nil {
					return err
				}
			}
			backup := ""
			if f.backupNew {
				if err := writeExclusive(path+BackupSuffix, f.orig, f.mode); err != nil {
					return &FileError{Path: path + BackupSuffix, Err: err}
				}
				backup = path + BackupSuffix
				w.backups = append(w.backups, backup)
			}
			fail := func(err error) error {
				if backup != "" && os.Remove(backup) == nil {
					w.backups = slices.DeleteFunc(w.backups, func(b string) bool { return b == backup })
				}
				var fe *FileError
				var r *Refusal
				if !errors.As(err, &fe) && !errors.As(err, &r) {
					err = &FileError{Path: path, Err: err}
				}

				return err
			}
			if f.changed() {
				if f.present {
					created, err := mkdirs(filepath.Dir(path), 0o755)
					applied.DirsCreated = append(applied.DirsCreated, created...)
					if err == nil {
						err = writeAtomic(f)
					}
					if err != nil {
						if len(created) > 0 {
							_, _ = writeManifest(mpath, applied)
						}

						return fail(err)
					}
				} else if err := removeChecked(f); err != nil {
					return fail(err)
				}
				w.changed = append(w.changed, path)
			}
			if f.backupDelete != "" {
				if err := os.Remove(f.backupDelete); err != nil && !errors.Is(err, fs.ErrNotExist) {
					return &FileError{Path: f.backupDelete, Err: err}
				}
			}
			if fr := p.man.Files[path]; fr != nil {
				c := *fr
				applied.Files[path] = &c
			} else {
				delete(applied.Files, path)
			}
			if f.adopted {
				for _, d := range p.adopt[p.env.skillRootOf(path)] {
					if !slices.Contains(applied.DirsCreated, d) {
						applied.DirsCreated = append(applied.DirsCreated, d)
					}
				}
			}
			inFile := func(it Item) bool { return it.File == path }
			if err := update(inFile, inFile); err != nil {
				return err
			}
		}
		if s.record != nil {
			applied.Harnesses[s.name] = s.record
		} else {
			delete(applied.Harnesses, s.name)
		}
		if !req.Uninstall {
			applied.Server, applied.Binary = p.man.Server, p.man.Binary
		}
		if err := commit(); err != nil {
			return err
		}
	}
	// docs/implementation-rules/internal-harness.md#run-ordering
	deepest := slices.Clone(applied.DirsCreated)
	sort.SliceStable(deepest, func(i, j int) bool {
		return strings.Count(deepest[i], string(filepath.Separator)) > strings.Count(deepest[j], string(filepath.Separator))
	})
	gone := map[string]bool{}
	for _, d := range deepest {
		if entries, err := os.ReadDir(d); err == nil && len(entries) == 0 {
			gone[d] = os.Remove(d) == nil
		} else if errors.Is(err, fs.ErrNotExist) {
			gone[d] = true
		}
	}
	var left []string
	for _, d := range applied.DirsCreated {
		if !gone[d] {
			left = append(left, d)
		}
	}
	if !slices.Equal(left, applied.DirsCreated) && len(applied.Harnesses) > 0 {
		applied.DirsCreated = left
		_, err := writeManifest(mpath, applied)

		return err
	}

	return nil
}

func writeFirst(path string, m *Manifest) error {
	created, err := writeManifest(path, m)
	m.DirsCreated = append(m.DirsCreated, created...)
	if err == nil && len(created) > 0 {
		_, err = writeManifest(path, m)
	}

	return err
}

func writeManifest(path string, m *Manifest) ([]string, error) {
	created, err := mkdirs(filepath.Dir(path), 0o700)
	if err != nil {
		return created, &FileError{Path: path, Err: err}
	}
	f := &fileState{path: path, mode: 0o600, present: true, cur: m.encode()}
	if data, err := os.ReadFile(path); err == nil {
		f.exists, f.orig = true, data
	}

	if err := writeAtomic(f); err != nil {
		return created, err
	}

	return created, syncDir(filepath.Dir(path))
}

var syncDir = func(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return &FileError{Path: dir, Err: err}
	}
	err = d.Sync()
	if cerr := d.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return &FileError{Path: dir, Err: err}
	}

	return nil
}

func mkdirs(dir string, perm fs.FileMode) ([]string, error) {
	var missing []string
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Lstat(d); err == nil {
			break
		}
		missing = append([]string{d}, missing...)
		if filepath.Dir(d) == d {
			break
		}
	}
	var created []string
	for _, d := range missing {
		if err := os.Mkdir(d, perm); err != nil && !errors.Is(err, fs.ErrExist) {
			return created, err
		}
		created = append(created, d)
	}

	return created, nil
}

func changedSince(f *fileState) error {
	changed := &Refusal{Problem: f.path + " changed while installing", Next: "run agentfeedback install or uninstall again"}
	if f.target != "" {
		if t, err := filepath.EvalSymlinks(f.path); err != nil || t != f.target {
			return changed
		}
	} else if info, err := os.Lstat(f.path); f.planned && err == nil && info.Mode()&fs.ModeSymlink != 0 {
		return changed
	}
	data, err := os.ReadFile(f.dest())
	exists := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return &FileError{Path: f.path, Err: err}
	}
	if exists != f.exists || !bytes.Equal(data, f.orig) {
		return changed
	}

	return nil
}

func writeAtomic(f *fileState) error {
	dest := f.dest()
	tmp, err := os.CreateTemp(filepath.Dir(dest), "."+filepath.Base(dest)+"-*")
	if err != nil {
		return &FileError{Path: f.path, Err: err}
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	_, err = tmp.Write(f.cur)
	if err == nil {
		err = tmp.Chmod(f.mode)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return &FileError{Path: f.path, Err: err}
	}
	if beforeRename != nil {
		beforeRename(f.path)
	}
	if err := changedSince(f); err != nil {
		return err
	}
	if err := os.Rename(name, dest); err != nil {
		return &FileError{Path: f.path, Err: err}
	}

	return syncDir(filepath.Dir(dest))
}

var beforeRename func(path string)

func removeChecked(f *fileState) error {
	if err := changedSince(f); err != nil {
		return err
	}
	if err := os.Remove(f.dest()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return &FileError{Path: f.path, Err: err}
	}

	return nil
}

func writeExclusive(path string, data []byte, mode fs.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(path, mode)
	}

	return err
}

func (p *plan) statuses(namesWanted []string) []HarnessStatus {
	out := make([]HarnessStatus, 0, len(namesWanted))
	for _, name := range namesWanted {
		hs := p.status(name)
		for _, n := range p.notes[name] {
			if !slices.Contains(hs.Notes, n) {
				hs.Notes = append(hs.Notes, n)
			}
		}
		out = append(out, hs)
	}

	return out
}

func (p *plan) status(name string) (hs HarnessStatus) {
	hs = HarnessStatus{Name: name, Mode: "-", Skill: "-", MCP: "-", Hook: "-", Reminder: "-", Docs: "-", Triage: "-", Rule: "-"}
	defer func() {
		if hs.Skill == "-" && p.env.pluginSkill(name) {
			hs.Skill = "external"
		}
		for col, base := range map[*string]string{&hs.Skill: "agentfeedback", &hs.Triage: TriageDir} {
			for _, dir := range p.env.skillDirs(name) {
				root := filepath.Join(dir, base)
				if *col != "-" || !p.externalNow(root) {
					continue
				}
				want, err := treeWant(root)
				if err != nil {
					// docs/implementation-rules/internal-harness.md#skill-directories-and-status
					hs.Notes = append(hs.Notes, "cannot tell whether "+root+" is install's: "+err.Error())

					continue
				}
				if _, ok := adoptableDir(root, want); !ok {
					*col = "external"
				}
			}
		}
	}()
	rec := p.man.Harnesses[name]
	if rec == nil {
		return hs
	}
	hs.Mode = rec.Mode
	if rec.Mode == ModeCLI {
		hs.Binary = rec.Binary
	}
	wired := map[string]string{RoleMCP: "url"}
	for _, it := range rec.Items {
		if it.Role != RoleMCP {
			continue
		}
		if bin, ok := stdioCommand(it); ok {
			wired[RoleMCP] = "stdio"
			hs.Binary = cmp.Or(bin, rec.Binary)
		}
	}
	col := map[string]*string{RoleSkill: &hs.Skill, RoleMCP: &hs.MCP, RoleHook: &hs.Hook, RoleReminder: &hs.Reminder, RoleDocs: &hs.Docs, RoleTriage: &hs.Triage, RoleRule: &hs.Rule}
	for _, it := range rec.Items {
		c := col[it.Role]
		ok, err := p.present(it)
		switch {
		case err != nil || !ok:
			*c = "missing"
		case *c == "-":
			*c = "wired"
			if w := wired[it.Role]; w != "" {
				*c = w
			}
		}
	}

	return hs
}

func stdioCommand(it Item) (string, bool) {
	switch it.Kind {
	case KindClaudeMCP:
		if len(it.Stdio) > 0 {
			return it.Stdio[0], true
		}
	case KindJSONMember:
		var v struct {
			Command json.RawMessage `json:"command"`
		}
		if json.Unmarshal(it.Value, &v) != nil || len(v.Command) == 0 {
			return "", false
		}
		var bin string
		if json.Unmarshal(v.Command, &bin) == nil {
			return bin, true
		}
		var argv []string
		if json.Unmarshal(v.Command, &argv) == nil && len(argv) > 0 {
			return argv[0], true
		}

		return "", true
	case KindTOMLBlock:
		var m struct {
			MCPServers map[string]struct {
				Command *string `toml:"command"`
			} `toml:"mcp_servers"`
		}
		if toml.Unmarshal([]byte(it.Text), &m) != nil {
			return "", false
		}
		if c := m.MCPServers["agentfeedback"].Command; c != nil {
			return *c, true
		}
	}

	return "", false
}

func (e Env) Status() ([]HarnessStatus, error) {
	man, _, err := LoadManifest(e.ManifestPath())
	if err != nil {
		return nil, err
	}
	located, _ := e.withRecorded(man)
	p := newPlan(located, man)
	out := p.statuses(names)
	versions := map[string]string{}
	for i := range out {
		out[i].Detected = e.Detect(out[i].Name)
		if out[i].Name == "opencode-v1" && e.OpenCodeMajor() == 2 {
			// docs/implementation-rules/internal-harness.md#skill-directories-and-status
			if man.Harnesses["opencode-v1"] != nil {
				out[i].Problems = append(out[i].Problems, "OpenCode 2 does not run the installed opencode-v1 plugin; run agentfeedback install opencode-v2, which replaces it")
			}
		}
		if out[i].Name == "opencode-v2" && e.OpenCodeMajor() == 1 && man.Harnesses["opencode-v2"] != nil {
			out[i].Problems = append(out[i].Problems, "OpenCode 1.x does not run the installed opencode-v2 plugin; run agentfeedback install opencode-v1, which replaces it")
		}
		if major := e.OpenCodeMajor(); major != 1 && major != 2 && (out[i].Name == "opencode-v1" || out[i].Name == "opencode-v2" && man.Harnesses["opencode-v2"] != nil) {
			if _, err := e.LookPath("opencode"); err == nil {
				out[i].Problems = append(out[i].Problems, OpenCodeUnknownVersion)
			}
		}
		if v, ok := Verification(out[i].Name); ok {
			out[i].Verification = &v
		}
		if e.Version == nil || out[i].Binary == "" {
			continue
		}
		v, ok := versions[out[i].Binary]
		if !ok {
			v = e.Version(out[i].Binary)
			versions[out[i].Binary] = v
		}
		out[i].BinaryVersion = v
	}

	return out, nil
}

func (e Env) Recorded() ([]string, error) {
	man, _, err := LoadManifest(e.ManifestPath())
	if err != nil {
		return nil, err
	}
	var out []string
	for _, n := range names {
		if man.Harnesses[n] != nil {
			out = append(out, n)
		}
	}

	return out, nil
}

func (e Env) Server() (string, error) {
	man, _, err := LoadManifest(e.ManifestPath())
	if err != nil {
		return "", err
	}

	return man.Server, nil
}

func (e Env) LegacyHooks() ([]string, error) {
	man, _, err := LoadManifest(e.ManifestPath())
	if err != nil {
		return nil, err
	}
	legacy := func(b []byte) bool {
		return bytes.Contains(b, []byte("flush --hook")) || bytes.Contains(b, []byte(`"flush", "--hook"`))
	}
	var out []string
	for _, n := range names {
		rec := man.Harnesses[n]
		if rec == nil || rec.Mode != ModeCLI {
			continue
		}
		for _, it := range rec.Items {
			if it.Role != RoleHook {
				continue
			}
			old := legacy(it.Value) || legacy([]byte(it.Text))
			if !old && it.Kind == KindPluginFile && it.File != "" {
				if data, err := os.ReadFile(it.File); err == nil {
					old = legacy(data)
				}
			}
			if old {
				out = append(out, n)

				break
			}
		}
	}

	return out, nil
}
