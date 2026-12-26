package detect

import "time"

type Config struct {
	Nudge                                  bool
	SameTool, SameCommand, SessionFailures int
	IntervalMinutes                        int
	MaxPerSession                          int
}

func Defaults() Config {
	return Config{Nudge: true, SameTool: 3, SameCommand: 2, SessionFailures: 5, IntervalMinutes: 20, MaxPerSession: 3}
}

func (c Config) Normalized() Config {
	d := Defaults()
	fix := func(v *int, def int) {
		if *v <= 0 {
			*v = def
		}
	}
	fix(&c.SameTool, d.SameTool)
	fix(&c.SameCommand, d.SameCommand)
	fix(&c.SessionFailures, d.SessionFailures)
	fix(&c.IntervalMinutes, d.IntervalMinutes)
	fix(&c.MaxPerSession, d.MaxPerSession)

	return c
}

// docs/session-stores.md#cursor
type CursorSession struct {
	ConversationID string   `json:"conversation_id"`
	TranscriptPath string   `json:"transcript_path"`
	WorkspaceRoots []string `json:"workspace_roots"`
	Cwd            string   `json:"cwd,omitempty"`
}

// docs/security.md#what-gets-stored
type State struct {
	Tools          map[string]int `json:"tools"`
	Commands       map[string]int `json:"commands"`
	Failures       int            `json:"failures"`
	Total          int            `json:"total"`
	LastTool       string         `json:"last_tool,omitempty"`
	LastCommand    string         `json:"last_command_digest,omitempty"`
	LastExit       int            `json:"last_exit"`
	LastErrorClass string         `json:"last_error_class,omitempty"`
	Nudges         int            `json:"nudges"`
	LastNudge      time.Time      `json:"last_nudge,omitzero"`
	// docs/implementation-rules/internal-detect.md#note-text
	Pending      bool           `json:"pending"`
	PendingFacts *Facts         `json:"pending_facts,omitempty"`
	Created      time.Time      `json:"created"`
	Updated      time.Time      `json:"updated"`
	Cursor       *CursorSession `json:"cursor,omitempty"`
}

type Input struct {
	Harness string
	Event   string
	Ev      Event
	Config  Config
	Now     time.Time
	Filed   func() bool
}

const (
	ReasonSameTool    = "same_tool"
	ReasonSameCommand = "same_command"
	ReasonSession     = "session"
)

type Facts struct {
	Reason    string `json:"reason"`
	Tool      string `json:"tool,omitempty"`
	Count     int    `json:"count"`
	Exit      int    `json:"exit"`
	SinceLast bool   `json:"since_last,omitempty"`
	Command   string `json:"-"`
}

type Decision struct {
	Nudge bool
	Facts Facts
}

func (s *State) crossed(c Config) (string, int, bool) {
	switch {
	case s.LastTool != "" && s.Tools[s.LastTool] >= c.SameTool:
		return ReasonSameTool, s.Tools[s.LastTool], true
	case s.LastCommand != "" && s.Commands[s.LastCommand] >= c.SameCommand:
		return ReasonSameCommand, s.Commands[s.LastCommand], true
	case s.Failures >= c.SessionFailures:
		return ReasonSession, s.Failures, true
	}

	return "", 0, false
}

func (s *State) eligible(in Input, c Config) bool {
	if !c.Nudge || s.Nudges >= c.MaxPerSession {
		return false
	}

	return s.LastNudge.IsZero() || in.Now.Sub(s.LastNudge) >= time.Duration(c.IntervalMinutes)*time.Minute
}

func (s *State) give(now time.Time) {
	s.Nudges++
	s.LastNudge = now
	s.Tools, s.Commands, s.Failures = map[string]int{}, map[string]int{}, 0
	s.Pending, s.PendingFacts = false, nil
}

// docs/implementation-rules/internal-detect.md#note-text
func Decide(s *State, in Input) Decision {
	c := in.Config.Normalized()
	if s.Tools == nil {
		s.Tools = map[string]int{}
	}
	if s.Commands == nil {
		s.Commands = map[string]int{}
	}
	if s.Created.IsZero() {
		s.Created = in.Now
	}
	s.Updated = in.Now
	ev := in.Ev
	var d Decision
	give := func(f Facts) {
		if in.Filed != nil && in.Filed() {
			s.Pending, s.PendingFacts = false, nil

			return
		}
		d = Decision{Nudge: true, Facts: f}
		s.give(in.Now)
	}
	try := func(command string) {
		reason, n, ok := s.crossed(c)
		if !ok {
			return
		}
		if !s.eligible(in, c) {
			return
		}
		f := Facts{Reason: reason, Tool: s.LastTool, Count: n, Exit: s.LastExit, SinceLast: s.Nudges > 0}
		if !CanDeliver(in.Harness, in.Event) {
			s.Pending, s.PendingFacts = true, &f

			return
		}
		f.Command = command
		give(f)
	}
	switch ev.Class {
	case ClassToolFailed:
		if ev.Ignore != "" {
			return d
		}
		s.Failures++
		s.Total++
		s.LastTool, s.LastExit, s.LastErrorClass, s.LastCommand = ev.Tool, ev.ExitCode, ev.ErrorClass, ""
		if ev.Tool != "" {
			s.Tools[ev.Tool]++
		}
		if ev.Command != "" {
			s.LastCommand = CommandDigest(ev.Command)
			s.Commands[s.LastCommand]++
		}
		try(ev.Command)
	case ClassDeliver:
		if s.Pending && s.PendingFacts != nil && s.eligible(in, c) {
			give(*s.PendingFacts)
		}
		if ev.EndsTurn {
			s.Pending, s.PendingFacts = false, nil
		}
	case ClassTurnEnd:
		s.Pending, s.PendingFacts = false, nil
	}

	return d
}
