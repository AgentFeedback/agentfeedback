// docs/security.md#what-gets-stored
package detect

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

const (
	ClassToolFailed = "tool_failed"
	ClassTurnEnd    = "turn_end"
	ClassDeliver    = "deliver"
)

const (
	IgnoreInterrupt  = "interrupt"
	IgnorePermission = "permission"
	IgnoreSelf       = "self"
)

type Event struct {
	Class      string
	SessionID  string
	Cwd        string
	Tool       string
	Command    string
	ArgsDigest string
	ExitCode   int
	ErrorClass string
	Ignore     string
	EndsTurn   bool
	Cursor     CursorSession
}

type object map[string]json.RawMessage

func decode(payload []byte) (object, bool) {
	var o object
	if json.Unmarshal(payload, &o) != nil || o == nil {
		return nil, false
	}

	return o, true
}

func (o object) str(names ...string) string {
	for _, n := range names {
		var s string
		if raw, ok := o[n]; ok && json.Unmarshal(raw, &s) == nil && s != "" {
			return s
		}
	}

	return ""
}

func (o object) boolean(name string) bool {
	var b bool
	if raw, ok := o[name]; ok && json.Unmarshal(raw, &b) == nil {
		return b
	}

	return false
}

func (o object) firstString(name string) string {
	var arr []string
	if raw, ok := o[name]; ok && json.Unmarshal(raw, &arr) == nil && len(arr) > 0 {
		return arr[0]
	}

	return ""
}

func (o object) raw(names ...string) json.RawMessage {
	for _, n := range names {
		if raw, ok := o[n]; ok && string(raw) != "null" {
			return raw
		}
	}

	return nil
}

func (o object) sub(names ...string) object {
	raw := o.raw(names...)
	if raw == nil {
		return nil
	}
	if s, ok := asString(raw); ok {
		raw = json.RawMessage(s)
	}
	out, _ := decode(raw)

	return out
}

func asString(raw json.RawMessage) (string, bool) {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return "", false
	}

	return s, true
}

func digest(b []byte) string {
	sum := sha256.Sum256(b)

	return hex.EncodeToString(sum[:])[:12]
}

func CommandDigest(command string) string {
	return digest([]byte(strings.Join(strings.Fields(command), " ")))
}

var (
	exitLine   = regexp.MustCompile(`^Exit code (-?\d+)\s*$`)
	assignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
)

func IsSelf(command string) bool {
	for _, part := range strings.FieldsFunc(command, func(r rune) bool { return r == '&' || r == '|' || r == ';' || r == '\n' }) {
		words := strings.Fields(strings.TrimLeft(part, "({ \t\r"))
		for len(words) > 0 && assignment.MatchString(words[0]) {
			words = words[1:]
		}
		if len(words) > 0 {
			switch words[0] {
			case "env", "exec", "sudo", "command", "time":
				words = words[1:]
			}
		}
		for len(words) > 0 && assignment.MatchString(words[0]) {
			words = words[1:]
		}
		if len(words) == 0 {
			continue
		}
		w := words[0]
		if i := strings.LastIndexAny(w, `/\`); i >= 0 {
			w = w[i+1:]
		}
		if w == "agentfeedback" {
			return true
		}
	}

	return false
}

const maxToolName = 64

// docs/implementation-rules/internal-detect.md#payload-fields
func SafeTool(tool string) string {
	out := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == ':', r == '/', r == '-':
			return r
		}

		return '_'
	}, tool)
	if len(out) > maxToolName {
		out = out[:maxToolName]
	}

	return out
}

// docs/implementation-rules/internal-detect.md#payload-fields
var errorClasses = map[string]bool{"error": true, "exit": true, "timeout": true, "permission_denied": true, "interrupt": true}

func errorClass(c string) string {
	if errorClasses[c] {
		return c
	}

	return "error"
}

func exitFromError(msg string) int {
	first, _, _ := strings.Cut(msg, "\n")
	if m := exitLine.FindStringSubmatch(strings.TrimSpace(first)); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil {
			return n
		}
	}

	return -1
}

func failure(sessionID, cwd, tool string, input json.RawMessage, command string) Event {
	ev := Event{Class: ClassToolFailed, SessionID: sessionID, Cwd: cwd, Tool: tool, Command: command, ExitCode: -1, ErrorClass: "error"}
	if len(input) > 0 {
		ev.ArgsDigest = digest(input)
	}
	if IsSelf(command) || strings.Contains(strings.ToLower(tool), "agentfeedback") {
		ev.Ignore = IgnoreSelf
	}

	return ev
}

func commandOf(input object, names ...string) string {
	if input == nil {
		return ""
	}

	return input.str(names...)
}

func turnEnd(sessionID, cwd string) Event {
	return Event{Class: ClassTurnEnd, SessionID: sessionID, Cwd: cwd, ExitCode: -1, EndsTurn: true}
}

// docs/implementation-rules/internal-detect.md#payload-fields
func Parse(harness, event string, payload []byte) (Event, bool) {
	ev, ok := parse(harness, event, payload)
	if ok && ev.Class == ClassToolFailed {
		ev.Tool = SafeTool(ev.Tool)
		ev.ErrorClass = errorClass(ev.ErrorClass)
	}

	return ev, ok
}

func KnownEvent(harness, event string) bool {
	_, ok := parse(harness, event, []byte("{}"))

	return ok
}

func parse(harness, event string, payload []byte) (Event, bool) {
	o, ok := decode(bytes.TrimSpace(payload))
	if !ok {
		return Event{}, false
	}
	switch harness {
	case "claude-code":
		switch event {
		case "PostToolUseFailure":
			input := o.raw("tool_input")
			ev := failure(o.str("session_id"), o.str("cwd"), o.str("tool_name"), input, commandOf(o.sub("tool_input"), "command"))
			msg := o.str("error")
			if ev.ExitCode = exitFromError(msg); ev.ExitCode >= 0 {
				ev.ErrorClass = "exit"
			}
			if o.boolean("is_interrupt") {
				ev.Ignore = IgnoreInterrupt
			}

			return ev, true
		case "Stop":
			return turnEnd(o.str("session_id"), o.str("cwd")), true
		}
	case "devin":
		switch event {
		case "PostToolUse":
			response := o.sub("tool_response")
			if string(response.raw("success")) != "false" {
				return Event{SessionID: o.str("session_id"), Cwd: o.str("cwd"), ExitCode: -1}, true
			}
			return failure(o.str("session_id"), o.str("cwd"), o.str("tool_name"), o.raw("tool_input"), commandOf(o.sub("tool_input"), "command")), true
		case "Stop":
			return turnEnd(o.str("session_id"), o.str("cwd")), true
		}
	case "amp", "cline":
		sid, cwd := o.str("session_id"), o.str("cwd")
		switch {
		case harness == "amp" && event == "tool.result":
			if o.str("status") != "error" {
				return Event{SessionID: sid, Cwd: cwd, ExitCode: -1}, true
			}
			return failure(sid, cwd, o.str("tool"), o.raw("input"), commandOf(o.sub("input"), "command")), true
		case harness == "cline" && event == "afterTool":
			if !o.boolean("is_error") {
				return Event{SessionID: sid, Cwd: cwd, ExitCode: -1}, true
			}
			return failure(sid, cwd, o.str("tool"), o.raw("input"), commandOf(o.sub("input"), "command")), true
		case harness == "amp" && event == "agent.end", harness == "cline" && event == "afterRun":
			return turnEnd(sid, cwd), true
		}
	case "codex":
		if event == "Stop" {
			return turnEnd(o.str("session_id"), o.str("cwd")), true
		}
	case "cursor":
		sid := o.str("conversation_id", "session_id")
		var roots []string
		if json.Unmarshal(o["workspace_roots"], &roots) != nil {
			roots = nil
		}
		cwd := o.str("cwd")
		cursor := CursorSession{
			ConversationID: o.str("conversation_id"),
			TranscriptPath: o.str("transcript_path"),
			WorkspaceRoots: roots,
			Cwd:            cwd,
		}
		if raw, present := o["cwd"]; present {
			if value, ok := asString(raw); !ok || value == "" {
				// docs/implementation-rules/internal-detect.md#payload-fields
				cursor.TranscriptPath = ""
			}
		}
		if cwd == "" && len(roots) > 0 {
			cwd = roots[0]
		}
		switch event {
		case "postToolUseFailure":
			ev := failure(sid, cwd, o.str("tool_name"), o.raw("tool_input"), commandOf(o.sub("tool_input"), "command"))
			ev.Cursor = cursor
			if ft := o.str("failure_type"); ft != "" {
				ev.ErrorClass = ft
			}
			switch {
			case o.boolean("is_interrupt") || strings.Contains(ev.ErrorClass, "interrupt") || ev.ErrorClass == "aborted" || ev.ErrorClass == "cancelled":
				ev.Ignore = IgnoreInterrupt
			case ev.ErrorClass == "permission_denied":
				ev.Ignore = IgnorePermission
			}

			return ev, true
		case "stop", "sessionEnd":
			ev := turnEnd(sid, cwd)
			ev.Cursor = cursor

			return ev, true
		}
	case "copilot":
		sid := o.str("sessionId", "session_id")
		cwd := o.str("cwd")
		switch event {
		case "postToolUseFailure", "PostToolUseFailure":
			input := o.raw("toolArgs", "tool_input")
			args := o.sub("toolArgs", "tool_input")
			if s, isStr := asString(input); isStr {
				input = json.RawMessage(s)
			}
			ev := failure(sid, cwd, o.str("toolName", "tool_name"), input, commandOf(args, "command"))
			if ev.ExitCode = exitFromError(o.str("error")); ev.ExitCode >= 0 {
				ev.ErrorClass = "exit"
			}

			return ev, true
		case "agentStop", "Stop":
			return turnEnd(sid, cwd), true
		}
	case "antigravity":
		sid := o.str("conversationId")
		cwd := o.firstString("workspacePaths")
		switch event {
		case "PostToolUse":
			if o.str("error") == "" {
				return Event{SessionID: sid, Cwd: cwd, ExitCode: -1}, true
			}
			call := o.sub("toolCall")
			var input json.RawMessage
			tool := ""
			var args object
			if call != nil {
				input = call.raw("args")
				tool = call.str("name")
				args = call.sub("args")
			}

			return failure(sid, cwd, tool, input, commandOf(args, "CommandLine", "command", "Command")), true
		case "PreInvocation":
			return Event{Class: ClassDeliver, SessionID: sid, Cwd: cwd, ExitCode: -1}, true
		case "Stop":
			return turnEnd(sid, cwd), true
		}
	case "opencode-v1", "opencode", "opencode-v2":
		sid := o.str("sessionID")
		cwd := o.str("cwd")
		switch event {
		case "tool.execute.after":
			ev := failure(sid, cwd, o.str("tool"), o.raw("args"), commandOf(o.sub("args"), "command"))
			var exit int
			if raw, ok := o["exit"]; ok && json.Unmarshal(raw, &exit) == nil {
				if exit == 0 {
					return Event{SessionID: sid, Cwd: cwd, ExitCode: 0}, true
				}
				ev.ExitCode, ev.ErrorClass = exit, "exit"
			}

			return ev, true
		case "session.idle":
			return Event{Class: ClassDeliver, SessionID: sid, Cwd: cwd, ExitCode: -1, EndsTurn: true}, true
		}
	case "omp", "pi":
		sid := o.str("session_id")
		cwd := o.str("cwd")
		end := "agent_end"
		if harness == "pi" {
			end = "agent_settled"
		}
		switch event {
		case "tool_result":
			if raw, ok := o["is_error"]; ok && string(raw) == "false" {
				return Event{SessionID: sid, Cwd: cwd, ExitCode: -1}, true
			}

			ev := failure(sid, cwd, o.str("tool"), o.raw("input"), commandOf(o.sub("input"), "command"))
			if o.boolean("is_interrupt") {
				ev.Ignore = IgnoreInterrupt
			}
			return ev, true
		case end:
			return turnEnd(sid, cwd), true
		}
	}

	return Event{}, false
}

func CanDeliver(harness, event string) bool {
	switch harness + " " + event {
	case "claude-code PostToolUseFailure", "cursor postToolUseFailure", "copilot postToolUseFailure", "copilot PostToolUseFailure",
		"devin PostToolUse", "amp tool.result", "cline afterTool",
		"omp tool_result", "pi tool_result", "antigravity PreInvocation", "opencode-v1 session.idle", "opencode session.idle", "opencode-v2 session.idle":
		return true
	}

	return false
}
