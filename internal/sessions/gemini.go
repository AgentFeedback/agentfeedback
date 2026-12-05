package sessions

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const HarnessGeminiCLI = "gemini-cli"

// docs/implementation-rules/internal-sessions.md#formats-followed
type geminiReader struct{}

func init() { register(geminiReader{}) }

func (geminiReader) harness() string { return HarnessGeminiCLI }
func (geminiReader) name() string    { return "gemini-cli-jsonl" }

func (geminiReader) location(env Env) string {
	return filepath.Join(env.GeminiDir, "tmp")
}

func (r geminiReader) candidates(env Env) ([]candidate, []problem, error) {
	if env.GeminiDir == "" {
		return nil, nil, fs.ErrNotExist
	}
	root := r.location(env)
	dirs, err := os.ReadDir(root)
	if err != nil {
		return nil, nil, err
	}
	var out []candidate
	var problems []problem
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		chats := filepath.Join(root, d.Name(), "chats")
		files, err := os.ReadDir(chats)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			problems = append(problems, problem{path: chats, dir: true, reason: ioReason(err)})

			continue
		}
		cwd := ""
		if !env.Policy.Disabled {
			if cwd, err = projectRoot(filepath.Join(root, d.Name(), ".project_root")); err != nil {
				problems = append(problems, problem{path: chats, dir: true, reason: ".project_root: " + ioReason(err)})

				continue
			}
		}
		for _, f := range files {
			name := f.Name()
			if !f.Type().IsRegular() || !strings.HasPrefix(name, "session-") {
				continue
			}
			stem, ok := strings.CutSuffix(name, ".jsonl")
			if !ok {
				if stem, ok = strings.CutSuffix(name, ".json"); !ok {
					continue
				}
			}
			p := filepath.Join(chats, name)
			info, err := f.Info()
			if err != nil {
				problems = append(problems, problem{path: p, reason: ioReason(err)})

				continue
			}
			out = append(out, candidate{sessionID: stem, path: p, project: d.Name(), cwd: cwd, mtime: info.ModTime()})
		}
	}

	return out, problems, nil
}

const projectRootMax = 4 << 10

func projectRoot(p string) (string, error) {
	info, err := os.Stat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > projectRootMax {
		return "", nil
	}
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, projectRootMax+1))
	if err != nil {
		return "", err
	}
	if len(b) > projectRootMax {
		return "", nil
	}
	s := strings.TrimSpace(string(b))
	if !filepath.IsAbs(s) {
		return "", nil
	}

	return s, nil
}

func (geminiReader) gate(env Env, c candidate) (state, reason string) { return gateCwd(env, c) }

const (
	geminiShellTool   = "run_shell_command"
	geminiSkillTool   = "activate_skill"
	geminiUserDenied  = "[Operation Cancelled] Reason: User denied execution."
	geminiPolicyDeny  = "Tool execution denied by policy."
	geminiSessionCtx  = "<session_context>"
	geminiFuncRespKey = "functionResponse"
)

type gmPart struct {
	FunctionResponse *struct {
		Response struct {
			Output json.RawMessage `json:"output"`
			Error  json.RawMessage `json:"error"`
		} `json:"response"`
	} `json:"functionResponse"`
}

type gmToolCall struct {
	ID     string          `json:"id"`
	Name   string          `json:"name"`
	Args   json.RawMessage `json:"args"`
	Result json.RawMessage `json:"result"`
	Status string          `json:"status"`
}

func (r geminiReader) load(env Env, c candidate) (*transcript, error) {
	if strings.HasSuffix(c.path, ".json") {
		return nil, fmt.Errorf("%w: legacy single-document session file", errUnsupported)
	}

	return loadFile(env, c, func(rd io.Reader) (*transcript, error) { return r.parse(rd, c.cwd) })
}

type geminiParse struct {
	t      *transcript
	cwd    string
	index  map[string]int
	calls  map[string]map[string]*call
	dirs   []string
	skills map[*call]skillHit
	order  []*call
	ctxID  string
}

func (geminiReader) parse(r io.Reader, cwd string) (*transcript, error) {
	t := &transcript{}
	g := &geminiParse{t: t, cwd: t.addCwd(cwd), index: map[string]int{}, calls: map[string]map[string]*call{}, skills: map[*call]skillHit{}}
	if err := scanJSONL(r, t, g.line); err != nil {
		return nil, err
	}
	for _, d := range g.dirs {
		t.addCwd(d)
	}
	hits := make([]skillHit, 0, len(g.order))
	for _, c := range g.order {
		if h := g.skills[c]; h.name != "" {
			hits = append(hits, h)
		}
	}
	slices.SortStableFunc(hits, func(a, b skillHit) int { return cmp.Compare(a.offset, b.offset) })
	for _, h := range hits {
		t.addSkillHit(h.name, h.span, h.offset)
	}
	t.summarise(true)

	return t, nil
}

func (g *geminiParse) line(offset int64, body []byte) bool {
	var obj map[string]json.RawMessage
	if json.Unmarshal(body, &obj) != nil || obj == nil {
		return false
	}
	if raw, ok := obj["$set"]; ok {
		var set map[string]json.RawMessage
		if json.Unmarshal(raw, &set) != nil || set == nil {
			return false
		}
		var msgs []map[string]json.RawMessage
		if json.Unmarshal(set["messages"], &msgs) == nil {
			for _, m := range msgs {
				g.message(offset, m)
			}
		}

		return true
	}
	if raw, ok := obj["$rewindTo"]; ok {
		var id string

		return json.Unmarshal(raw, &id) == nil
	}
	if raw, ok := obj["$patch"]; ok {
		var patch map[string]json.RawMessage

		return json.Unmarshal(raw, &patch) == nil && patch != nil
	}
	if _, ok := obj["type"]; ok {
		return g.message(offset, obj)
	}
	var sid string
	if json.Unmarshal(obj["sessionId"], &sid) != nil || sid == "" {
		return false
	}
	if g.t.sessionID == "" {
		g.t.sessionID = sid
	}
	var dirs []string
	if json.Unmarshal(obj["directories"], &dirs) == nil {
		g.dirs = append(g.dirs, dirs...)
	}
	var start string
	if json.Unmarshal(obj["startTime"], &start) == nil {
		if ts, err := time.Parse(time.RFC3339Nano, start); err == nil {
			g.t.seen(ts)
		}
	}

	return true
}

func (g *geminiParse) message(offset int64, m map[string]json.RawMessage) bool {
	var id, typ string
	if json.Unmarshal(m["id"], &id) != nil || id == "" || json.Unmarshal(m["type"], &typ) != nil {
		return false
	}
	t := g.t
	i, ok := g.index[id]
	if !ok {
		i = len(t.entries)
		g.index[id] = i
		g.calls[id] = map[string]*call{}
		t.entries = append(t.entries, entry{offset: offset, span: id, cwd: g.cwd, kind: kindOther})
	}
	e := &t.entries[i]
	var ts string
	if json.Unmarshal(m["timestamp"], &ts) == nil {
		if at, err := time.Parse(time.RFC3339Nano, ts); err == nil {
			at = t.seen(at)
			if e.at.IsZero() {
				e.at = at
			}
		}
	}
	text, onlyResponses := geminiContent(m["content"])
	e.kind, e.text = kindOther, ""
	switch typ {
	case "user":
		if strings.HasPrefix(text, geminiSessionCtx) && (g.ctxID == "" || g.ctxID == id) {
			g.ctxID = id
			g.memory(text)
		}
		if !onlyResponses && !strings.HasPrefix(text, geminiSessionCtx) && !geminiSlashCommand(text) && strings.TrimSpace(text) != "" {
			e.kind, e.text = kindPrompt, text
		}
	case "gemini":
		var model string
		if json.Unmarshal(m["model"], &model) == nil && model != "" {
			e.model = model
		}
		var records []gmToolCall
		_ = json.Unmarshal(m["toolCalls"], &records)
		for n, rec := range records {
			g.updateCall(offset, id, n, e, rec)
		}
		switch {
		case len(e.calls) > 0:
			e.kind, e.text = kindToolCall, text
		case strings.TrimSpace(text) != "":
			e.kind, e.text = kindAssistantText, text
		}
	}

	return true
}

const (
	geminiContextFrom  = "--- Context from: "
	geminiContextEnd   = "--- End of Context from: "
	geminiMarkerClose  = " ---"
	geminiExtensionCtx = "<extension_context>"
	geminiProjectCtx   = "<project_context>"
)

func (g *geminiParse) memory(text string) {
	source, path := "", ""
	var body []string
	for line := range strings.SplitSeq(text, "\n") {
		switch {
		case path == "" && strings.TrimSpace(line) == geminiExtensionCtx:
			source = "extension"
		case path == "" && strings.TrimSpace(line) == geminiProjectCtx:
			source = "project"
		case path == "" && strings.HasPrefix(line, geminiContextFrom) && strings.HasSuffix(line, geminiMarkerClose):
			path, body = strings.TrimSuffix(strings.TrimPrefix(line, geminiContextFrom), geminiMarkerClose), nil
		case path != "" && line == geminiContextEnd+path+geminiMarkerClose:
			g.t.addInstruction(source, path, strings.Join(body, "\n"))
			path = ""
		case path != "":
			body = append(body, line)
		}
	}
}

func (g *geminiParse) updateCall(offset int64, id string, n int, e *entry, rec gmToolCall) {
	key := rec.ID
	if key == "" {
		key = fmt.Sprintf("#%d", n)
	}
	c, ok := g.calls[id][key]
	if !ok {
		c = &call{id: rec.ID}
		g.calls[id][key] = c
		e.calls = append(e.calls, c)
	}
	if rec.Name != "" {
		c.tool = rec.Name
	}
	if len(rec.Args) > 0 && c.tool == geminiSkillTool {
		var in struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(rec.Args, &in)
		if prev, ok := g.skills[c]; !ok || prev.name != in.Name {
			if !ok {
				g.order = append(g.order, c)
			}
			g.skills[c] = skillHit{name: in.Name, span: id, offset: offset}
		}
	}
	if len(rec.Args) > 0 {
		c.input = rec.Args
		var in struct {
			Command *string `json:"command"`
		}
		if json.Unmarshal(rec.Args, &in) == nil && in.Command != nil {
			c.command, c.hasCommand = *in.Command, true
		} else {
			c.command, c.hasCommand = "", false
		}
	}
	if c.result {
		return
	}
	switch rec.Status {
	case "success", "error", "cancelled":
	default:
		return
	}
	c.result, c.resultOffset = true, offset
	c.content = geminiResult(rec.Result)
	c.status = geminiStatus(rec.Status, c.content)
	if c.tool == geminiShellTool {
		c.content, c.status, c.exitCode = geminiShell(c.content, c.status)
	}
}

func geminiContent(raw json.RawMessage) (text string, onlyResponses bool) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, false
	}
	var parts []map[string]json.RawMessage
	if json.Unmarshal(raw, &parts) != nil {
		return "", false
	}
	var texts []string
	responses, others := 0, 0
	for _, raw := range parts {
		if _, ok := raw[geminiFuncRespKey]; ok {
			responses++

			continue
		}
		others++
		var s string
		var thought bool
		_ = json.Unmarshal(raw["thought"], &thought)
		if json.Unmarshal(raw["text"], &s) == nil && !thought {
			texts = append(texts, s)
		}
	}

	return strings.Join(texts, "\n"), responses > 0 && others == 0
}

func geminiResult(raw json.RawMessage) string {
	var parts []gmPart
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	var texts []string
	for _, p := range parts {
		if p.FunctionResponse == nil {
			continue
		}
		var s string
		if json.Unmarshal(p.FunctionResponse.Response.Error, &s) == nil {
			texts = append(texts, s)

			continue
		}
		if json.Unmarshal(p.FunctionResponse.Response.Output, &s) == nil {
			texts = append(texts, s)
		}
	}

	return strings.Join(texts, "\n")
}

var geminiSlash = regexp.MustCompile(`^/[A-Za-z][A-Za-z0-9_-]*$`)

func geminiSlashCommand(text string) bool {
	f := strings.Fields(text)

	return len(f) > 0 && geminiSlash.MatchString(f[0])
}

var (
	geminiExitLine     = regexp.MustCompile(`^Exit Code: (-?\d+)\s*$`)
	geminiSignalLine   = regexp.MustCompile(`^Signal: \S`)
	geminiTrailerLines = []string{"Error: ", "Exit Code: ", "Signal: ", "Background PIDs: ", "Process Group PGID: "}
)

func geminiTrailer(text string) []string {
	lines := strings.Split(strings.TrimRight(text, "\r\n"), "\n")
	i := len(lines)
	for i > 0 {
		l := strings.TrimRight(lines[i-1], "\r")
		if !slices.ContainsFunc(geminiTrailerLines, func(p string) bool { return strings.HasPrefix(l, p) }) {
			break
		}
		i--
	}

	return lines[i:]
}

// docs/implementation-rules/internal-sessions.md#gemini-cli
func geminiShell(content, status string) (string, string, *int) {
	text := content
	if rest, ok := strings.CutPrefix(text, "<untrusted_context>\n"); ok {
		rest = strings.TrimSuffix(strings.TrimRight(rest, "\n"), "</untrusted_context>")
		text = strings.TrimRight(rest, "\n")
	}
	text = strings.TrimPrefix(text, "Output: ")
	if status != statusOK && status != statusError {
		return text, status, nil
	}
	var exit *int
	signal := false
	for _, l := range geminiTrailer(text) {
		l = strings.TrimRight(l, "\r")
		if m := geminiExitLine.FindStringSubmatch(l); m != nil {
			if n, err := strconv.Atoi(m[1]); err == nil {
				exit = &n
			}
		}
		if geminiSignalLine.MatchString(l) {
			signal = true
		}
	}
	if exit != nil && *exit != 0 {
		return text, statusError, exit
	}
	if signal {
		return text, statusError, nil
	}

	return text, status, nil
}

func geminiStatus(status, content string) string {
	switch status {
	case "success":
		return statusOK
	case "cancelled":
		if strings.Contains(content, geminiUserDenied) {
			return statusDenied
		}

		return statusInterrupted
	default:
		if strings.Contains(content, geminiPolicyDeny) {
			return statusDenied
		}

		return statusError
	}
}
