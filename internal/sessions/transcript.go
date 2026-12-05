package sessions

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	kindOther         = "other"
	kindPrompt        = "prompt"
	kindInterrupt     = "interrupt"
	kindToolCall      = "tool_call"
	kindAssistantText = "assistant_text"
)

const (
	statusOK          = "ok"
	statusError       = "error"
	statusInterrupted = "interrupted"
	statusDenied      = "denied"
)

type transcript struct {
	size      int64
	head      string
	parsed    int
	badLines  []int64
	sessionID string
	cwds      []string
	lastCwd   string
	start     time.Time
	end       time.Time
	total     Counts
	lastModel string
	// docs/implementation-rules/internal-sessions.md#capture-and-metadata
	captureModel    string
	entries         []entry
	skillHits       []skillHit
	instructions    []recordedInstruction
	skillsAvailable []string
	captureOnly     bool
	storageOnly     bool
}

func (t *transcript) summarise(keep bool) {
	if t.storageOnly {
		t.total = Counts{Entries: t.parsed}
		return
	}
	t.total, t.lastModel = t.counts(0), t.model()
	if !keep {
		t.entries, t.badLines = nil, nil
		t.instructions, t.skillsAvailable = nil, nil
	}
}

type entry struct {
	offset int64
	span   string
	at     time.Time
	cwd    string
	model  string
	kind   string
	text   string
	calls  []*call
}

type call struct {
	id           string
	tool         string
	input        json.RawMessage
	command      string
	hasCommand   bool
	result       bool
	resultOffset int64
	status       string
	content      string
	exitCode     *int
}

// docs/implementation-rules/internal-sessions.md#capture-and-metadata
func (t *transcript) addEntry(e entry) {
	if t.captureOnly {
		e.text = ""
		for _, c := range e.calls {
			c.input, c.command, c.content = nil, "", ""
		}
	}
	t.entries = append(t.entries, e)
}

type skillHit struct {
	name   string
	dir    string
	span   string
	offset int64
}

// docs/implementation-rules/internal-sessions.md#capture-and-metadata
func (t *transcript) addSkillHit(name, span string, offset int64) {
	if name = strings.TrimSpace(name); name != "" && !t.captureOnly {
		t.skillHits = append(t.skillHits, skillHit{name: name, span: span, offset: offset})
	}
}

func (t *transcript) addSkillDir(dir, span string, offset int64) {
	if dir != "" && !t.captureOnly {
		t.skillHits = append(t.skillHits, skillHit{dir: dir, span: span, offset: offset})
	}
}

type recordedInstruction struct {
	source, path, text string
}

func (t *transcript) addInstruction(source, path, text string) {
	if t.captureOnly || strings.TrimSpace(text) == "" {
		return
	}
	for _, in := range t.instructions {
		if (path != "" && in.path == path) || (path == "" && in.path == "" && in.text == text) {
			return
		}
	}
	t.instructions = append(t.instructions, recordedInstruction{source: source, path: path, text: text})
}

func (t *transcript) addSkillAvailable(name string) {
	if name = strings.TrimSpace(name); name != "" && !t.captureOnly && !slices.Contains(t.skillsAvailable, name) {
		t.skillsAvailable = append(t.skillsAvailable, name)
	}
}

func (t *transcript) seen(at time.Time) time.Time {
	at = at.UTC()
	if t.start.IsZero() || at.Before(t.start) {
		t.start = at
	}
	if at.After(t.end) {
		t.end = at
	}

	return at
}

func (t *transcript) addCwd(cwd string) string {
	if cwd == "" || !filepath.IsAbs(cwd) {
		return ""
	}
	t.lastCwd = cwd
	if !slices.Contains(t.cwds, cwd) {
		t.cwds = append(t.cwds, cwd)
	}

	return cwd
}

func (t *transcript) counts(from int64) Counts {
	var c Counts
	for _, o := range t.badLines {
		if o >= from {
			c.Unparsed++
		}
	}
	for _, e := range t.entries {
		if e.offset < from {
			continue
		}
		c.Entries++
		switch e.kind {
		case kindPrompt:
			c.Prompts++
		case kindInterrupt:
			c.Interrupts++
		}
		for _, k := range e.calls {
			c.ToolCalls++
			switch k.status {
			case statusError:
				c.ToolErrors++
			case statusInterrupted:
				c.Interrupts++
			case statusDenied:
				c.Denials++
			}
		}
	}

	return c
}

func (t *transcript) model() string {
	for i := len(t.entries) - 1; i >= 0; i-- {
		if t.entries[i].model != "" {
			return t.entries[i].model
		}
	}

	return ""
}
