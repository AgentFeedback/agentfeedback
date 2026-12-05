// docs/implementation-rules/internal-skillgen.md#source-channels
package skillgen

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
)

//go:embed source
var sourceFS embed.FS

const (
	FormSkillMD  = "skill-md"
	FormAgentsMD = "agents-md"
	FormCursor   = "cursor"
	FormPrompt   = "prompt"
	FormMCP      = "mcp"

	FormPromptPowerShell = "prompt-powershell"
)

const (
	ChannelCLI   = "cli"
	ChannelFile  = "file"
	ChannelHTTP  = "http"
	ChannelMCP   = "mcp"
	ChannelSkill = "skill"

	ChannelCurl       = "curl"
	ChannelPowerShell = "powershell"
)

var channels = []string{ChannelCLI, ChannelFile, ChannelHTTP, ChannelCurl, ChannelPowerShell, ChannelMCP, ChannelSkill}

// docs/implementation-rules/internal-skillgen.md#source-channels
var formChannels = map[string][]string{
	FormSkillMD:  {ChannelCLI, ChannelFile, ChannelSkill},
	FormAgentsMD: {ChannelCLI, ChannelFile},
	FormCursor:   {ChannelCLI, ChannelFile},
	FormPrompt:   {ChannelHTTP, ChannelCurl},
	FormMCP:      {ChannelMCP},

	FormPromptPowerShell: {ChannelHTTP, ChannelPowerShell},
}

func Forms() []string {
	return []string{FormSkillMD, FormAgentsMD, FormCursor, FormPrompt, FormPromptPowerShell, FormMCP}
}

func Channels(form string) []string { return slices.Clone(formChannels[form]) }

// docs/implementation-rules/internal-skillgen.md#source-channels
func CarriesServer(form string) bool {
	return form == FormPrompt || form == FormPromptPowerShell || form == FormMCP
}

const serverPlaceholder = "<server URL>"

type Meta struct {
	Name          string   `json:"name"`
	Title         string   `json:"title"`
	Description   string   `json:"description"`
	Version       string   `json:"version"`
	License       string   `json:"license"`
	Compatibility string   `json:"compatibility"`
	Reminder      string   `json:"reminder"`
	Rule          string   `json:"rule"`
	ProjectRule   string   `json:"project_rule"`
	Fragments     []string `json:"fragments"`
}

func Reminder() (string, error) {
	m, _, err := Source()

	return m.Reminder, err
}

type Fragment struct {
	ID     string
	Shared string
	lines  []line
}

type line struct {
	text     string
	channels []string
}

var ErrUnknownForm = errors.New("unknown form")

type ServerError struct{ Raw, Reason string }

func (e *ServerError) Error() string { return fmt.Sprintf("server URL %q: %s", e.Raw, e.Reason) }

var (
	loadOnce  sync.Once
	meta      Meta
	fragments []Fragment
	loadErr   error
)

// docs/implementation-rules/internal-skillgen.md#source-channels
func Source() (Meta, []Fragment, error) {
	loadOnce.Do(func() { meta, fragments, loadErr = load(sourceFS) })

	return meta, fragments, loadErr
}

func load(fsys fs.FS) (Meta, []Fragment, error) {
	var m Meta
	data, err := fs.ReadFile(fsys, "source/skill.json")
	if err != nil {
		return m, nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return m, nil, fmt.Errorf("source/skill.json: %w", err)
	}
	if m.Name == "" || m.Title == "" || m.Description == "" || m.Version == "" || len(m.Fragments) == 0 {
		return m, nil, errors.New("source/skill.json: name, title, description, version and fragments are required")
	}
	if strings.ContainsAny(m.Reminder, "\r\n") {
		return m, nil, errors.New("source/skill.json: reminder must be one line")
	}
	if m.Rule == "" || m.ProjectRule == "" || strings.ContainsAny(m.Rule+m.ProjectRule, "\r\n") {
		return m, nil, errors.New("source/skill.json: rule and project_rule are required and must be one line each")
	}
	frags := make([]Fragment, 0, len(m.Fragments))
	for i, id := range m.Fragments {
		if slices.Contains(m.Fragments[:i], id) {
			return m, nil, fmt.Errorf("source/skill.json: fragment %q listed twice", id)
		}
		data, err := fs.ReadFile(fsys, "source/"+id+".md")
		if err != nil {
			return m, nil, err
		}
		f, err := parseFragment(id, string(data))
		if err != nil {
			return m, nil, err
		}
		frags = append(frags, f)
	}
	entries, err := fs.ReadDir(fsys, "source")
	if err != nil {
		return m, nil, err
	}
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".md")
		if ok && !slices.Contains(m.Fragments, id) {
			return m, nil, fmt.Errorf("source/%s is not listed in skill.json", e.Name())
		}
	}

	return m, frags, nil
}

var (
	blockStart = regexp.MustCompile(`^<!-- only: ([a-z ]+) -->$`)
	blockEnd   = "<!-- end -->"
)

func parseFragment(id, text string) (Fragment, error) {
	f := Fragment{ID: id}
	var open []string
	var shared []string
	for i, raw := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		where := fmt.Sprintf("source/%s.md:%d", id, i+1)
		if strings.Contains(raw, "\r") {
			return f, fmt.Errorf("%s: carriage return", where)
		}
		switch m := blockStart.FindStringSubmatch(raw); {
		case m != nil:
			if open != nil {
				return f, fmt.Errorf("%s: block opened inside a block", where)
			}
			open = strings.Fields(m[1])
			if len(open) == 0 {
				return f, fmt.Errorf("%s: block names no channel", where)
			}
			for _, c := range open {
				if !slices.Contains(channels, c) {
					return f, fmt.Errorf("%s: unknown channel %q", where, c)
				}
			}

			continue
		case raw == blockEnd:
			if open == nil {
				return f, fmt.Errorf("%s: end without a block", where)
			}
			open = nil

			continue
		case strings.HasPrefix(strings.TrimSpace(raw), "<!--"):
			return f, fmt.Errorf("%s: unrecognised directive %q (directives start in column 1)", where, raw)
		}
		f.lines = append(f.lines, line{text: raw, channels: open})
		if open == nil {
			shared = append(shared, raw)
		}
	}
	if open != nil {
		return f, fmt.Errorf("source/%s.md: block not closed", id)
	}
	if len(f.lines) == 0 || !strings.HasPrefix(f.lines[0].text, "## ") {
		return f, fmt.Errorf("source/%s.md: must start with a level-2 heading", id)
	}
	// docs/implementation-rules/internal-skillgen.md#source-channels
	if head := f.lines[0].channels; head != nil {
		for _, l := range f.lines {
			if !slices.Equal(l.channels, head) {
				return f, fmt.Errorf("source/%s.md: a heading inside a block needs every line in a block naming the same channels", id)
			}
		}
	}
	f.Shared = tidy(strings.Join(shared, "\n"))

	return f, nil
}

func (f Fragment) text(shown ...string) string {
	var out []string
	for _, l := range f.lines {
		if l.channels == nil || slices.ContainsFunc(l.channels, func(c string) bool { return slices.Contains(shown, c) }) {
			out = append(out, l.text)
		}
	}

	return tidy(strings.Join(out, "\n"))
}

func tidy(s string) string {
	var out []string
	var fence fenceState
	for _, l := range strings.Split(s, "\n") {
		if fence.inside() || fence.toggles(l) {
			fence.step(l)
			out = append(out, l)

			continue
		}
		l = strings.TrimRight(l, " \t")
		if l == "" && (len(out) == 0 || out[len(out)-1] == "") {
			continue
		}
		out = append(out, l)
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}

	return strings.Join(out, "\n")
}

type fenceState struct {
	char byte
	n    int
}

func (f *fenceState) inside() bool { return f.n > 0 }

func fenceRun(l string) (byte, int) {
	t := strings.TrimLeft(l, " ")
	if len(l)-len(t) > 3 || len(t) < 3 || (t[0] != '`' && t[0] != '~') {
		return 0, 0
	}
	n := len(t) - len(strings.TrimLeft(t, t[:1]))
	if n < 3 {
		return 0, 0
	}

	return t[0], n
}

func (f *fenceState) toggles(l string) bool { _, n := fenceRun(l); return n > 0 }

func (f *fenceState) step(l string) {
	c, n := fenceRun(l)
	switch {
	case f.n == 0 && n > 0:
		f.char, f.n = c, n
	case f.n > 0 && c == f.char && n >= f.n && strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), string(c))) == "":
		f.char, f.n = 0, 0
	}
}

// docs/implementation-rules/internal-skillgen.md#source-channels
var urlSafe = regexp.MustCompile(`^https?://[A-Za-z0-9.\-\[\]:]+(/[A-Za-z0-9._~%\-/]*)?$`)

func NormalizeServer(raw string) (string, error) {
	u, err := url.Parse(raw)
	switch {
	case err != nil:
		return "", &ServerError{raw, "it does not parse"}
	case u.Scheme != "http" && u.Scheme != "https":
		return "", &ServerError{raw, "the scheme is not http or https"}
	case u.Host == "" || u.Hostname() == "":
		return "", &ServerError{raw, "it has no host"}
	case u.User != nil:
		return "", &ServerError{raw, "it carries credentials"}
	case u.RawQuery != "" || u.ForceQuery:
		return "", &ServerError{raw, "it has a query"}
	case u.Fragment != "" || strings.Contains(raw, "#"):
		return "", &ServerError{raw, "it has a fragment"}
	}
	out := u.Scheme + "://" + u.Host + strings.TrimRight(u.EscapedPath(), "/")
	if !urlSafe.MatchString(out) {
		return "", &ServerError{raw, "it contains characters that are not safe in a shell command"}
	}

	return out, nil
}

func Render(form, server string) ([]byte, error) {
	chans := Channels(form)
	if chans == nil {
		return nil, fmt.Errorf("%w %q", ErrUnknownForm, form)
	}
	m, frags, err := Source()
	if err != nil {
		return nil, err
	}
	shown := serverPlaceholder
	if !CarriesServer(form) {
		server = ""
	}
	if server != "" {
		if shown, err = NormalizeServer(server); err != nil {
			return nil, err
		}
	}

	parts := make([]string, 0, len(frags))
	for _, f := range frags {
		if t := f.text(chans...); t != "" {
			parts = append(parts, strings.ReplaceAll(t, "{{server}}", shown))
		}
	}
	body := strings.Join(parts, "\n\n")

	var b strings.Builder
	switch form {
	case FormSkillMD:
		fmt.Fprintf(&b, "---\nname: %s\ndescription: %s\n", m.Name, yamlString(m.Description))
		if m.License != "" {
			fmt.Fprintf(&b, "license: %s\n", yamlString(m.License))
		}
		if m.Compatibility != "" {
			fmt.Fprintf(&b, "compatibility: %s\n", yamlString(m.Compatibility))
		}
		fmt.Fprintf(&b, "metadata:\n  author: AgentFeedback\n  version: %s\n---\n\n", yamlQuoted(m.Version))
		fmt.Fprintf(&b, "<!-- Generated by `agentfeedback skill render skill-md`; do not edit. -->\n\n")
		fmt.Fprintf(&b, "# %s\n\n%s\n", m.Title, body)
	case FormAgentsMD:
		fmt.Fprintf(&b, "<!-- %s:begin %s -->\n## %s\n\n%s\n\n%s\n<!-- %s:end -->\n",
			m.Name, m.Version, m.Title, m.Description, demote(body), m.Name)
	case FormCursor:
		fmt.Fprintf(&b, "---\ndescription: %s\nalwaysApply: false\n---\n\n# %s\n\n%s\n",
			yamlString(m.Description), m.Title, body)
	case FormPrompt, FormPromptPowerShell:
		fmt.Fprintf(&b, "# %s\n\nYou can report friction to the AgentFeedback server at %s over plain HTTP. "+
			"This needs a shell (curl, or PowerShell on Windows) or an HTTP tool that can set a request header; "+
			"with neither, you cannot file to this server. "+
			"The API key comes from the user or your configuration; never print it or put it in a report.\n\n%s\n",
			m.Title, shown, body)
	case FormMCP:
		fmt.Fprintf(&b, "# %s\n\nThis server collects friction reports from AI agents through its tools.", m.Title)
		if server != "" {
			fmt.Fprintf(&b, " Its HTTP API is at %s/api/v1.", shown)
		}
		fmt.Fprintf(&b, "\n\n%s\n", body)
	}

	return []byte(b.String()), nil
}

//go:embed prime.md
var primeText []byte

// docs/implementation-rules/internal-skillgen.md#prime
func Prime() []byte { return bytes.Clone(primeText) }

// docs/implementation-rules/internal-skillgen.md#prime
func PrimeFull() ([]byte, error) {
	m, frags, err := Source()
	if err != nil {
		return nil, err
	}
	parts := make([]string, 0, len(frags))
	for _, f := range frags {
		if t := f.text(ChannelCLI); t != "" {
			parts = append(parts, t)
		}
	}

	return []byte(fmt.Sprintf("# %s\n\n%s\n\n%s\n", m.Title, m.Description, strings.Join(parts, "\n\n"))), nil
}

var atxHeading = regexp.MustCompile(`^#{1,5}( |$)`)

func demote(s string) string {
	ls := strings.Split(s, "\n")
	var fence fenceState
	for i, l := range ls {
		if fence.inside() || fence.toggles(l) {
			fence.step(l)

			continue
		}
		if atxHeading.MatchString(l) {
			ls[i] = "#" + l
		}
	}

	return strings.Join(ls, "\n")
}

var yamlPlain = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9 .,;()/+_-]*[A-Za-z0-9.)]$`)

func yamlString(s string) string {
	switch strings.ToLower(s) {
	case "true", "false", "yes", "no", "on", "off", "null", "y", "n":
		return yamlQuoted(s)
	}
	if yamlPlain.MatchString(s) {
		return s
	}

	return yamlQuoted(s)
}

func yamlQuoted(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)

	return strings.TrimSuffix(b.String(), "\n")
}
