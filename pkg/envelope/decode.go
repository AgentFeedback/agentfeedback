package envelope

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"

	"github.com/agentfeedback/agentfeedback/v4/pkg/canonjson"
	"github.com/agentfeedback/agentfeedback/v4/pkg/schema"
)

var versionSpelling = regexp.MustCompile(`^[1-9][0-9]*$`)

func Decode(body []byte) (*Envelope, []schema.Detail, error) {
	return DecodeWithLimits(body, BodyLimit, MaxDepth)
}

// docs/implementation-rules/pkg-envelope.md#import-re-decodes-stored-envelopes
func DecodeWithLimits(body []byte, maxBytes, maxDepth int) (*Envelope, []schema.Detail, error) {
	if len(body) > maxBytes {
		return nil, nil, &Rejection{Status: 413, Code: "request_too_large", Message: fmt.Sprintf("body over %d bytes", maxBytes)}
	}
	det := newDetails()
	value, err := parse(body, det, maxDepth)
	if err != nil {
		return nil, nil, &Rejection{Status: 400, Code: "bad_request", Message: err.Error()}
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, nil, &Rejection{Status: 400, Code: "bad_request", Message: "body is a JSON value but not an object"}
	}
	d := &decoder{det: det, placed: map[string]bool{}}
	env, kindInferred := d.infer(object)
	warnings := det.flatten()
	if !kindInferred {
		warnings = append(warnings, schema.Validate(env.Kind, env.SchemaVersion, env.Payload, d.placed)...)
	}
	present := map[string]bool{"kind": true}
	for name, value := range map[string]string{
		"key": env.Key, "summary": env.Summary, "machine": env.Machine, "model": env.Model,
		"harness": env.Harness, "project": env.Project, "occurred_at": env.OccurredAt,
	} {
		present[name] = value != ""
	}
	for _, name := range recommended {
		if !present[name] {
			warnings = append(warnings, schema.Detail{Code: "missing_recommended", Pointer: "/" + name, Message: name + " is recommended"})
		}
	}
	return env, capWarnings(warnings), nil
}

// docs/implementation-rules/pkg-envelope.md#warnings-budget
const (
	WarningsMax   = 100
	WarningsBytes = 65536
)

const WarningsTruncated = "warnings_truncated"

func warningBytes(w schema.Detail) int {
	return len(w.Code) + len(w.Pointer)
}

func capWarnings(warnings []schema.Detail) []schema.Detail {
	total := 0
	for _, w := range warnings {
		total += warningBytes(w)
	}
	if len(warnings) <= WarningsMax && total <= WarningsBytes {
		return warnings
	}
	sorted := slices.Clone(warnings)
	slices.SortStableFunc(sorted, func(a, b schema.Detail) int {
		return cmp.Or(cmp.Compare(a.Pointer, b.Pointer), cmp.Compare(a.Code, b.Code), cmp.Compare(a.Message, b.Message))
	})
	budget := WarningsBytes - len(WarningsTruncated)
	kept, used := 0, 0
	for kept < len(sorted) && kept < WarningsMax-1 && used+warningBytes(sorted[kept]) <= budget {
		used += warningBytes(sorted[kept])
		kept++
	}
	withheld := len(sorted) - kept
	out := make([]schema.Detail, 0, kept+1)
	out = append(out, sorted[:kept]...)
	return append(out, schema.Detail{Code: WarningsTruncated, Pointer: "",
		Message: fmt.Sprintf("%d more warnings withheld; the first %d are listed in pointer order", withheld, kept)})
}

type decoder struct {
	det    *details
	placed map[string]bool
}

func (d *decoder) warn(code, message string, path ...string) {
	d.det.add(path, code, message)
}

func (d *decoder) infer(value map[string]any) (*Envelope, bool) {
	env := &Envelope{}

	for _, name := range envelopeMembers {
		if v, ok := value[name]; ok && v == nil {
			d.warn("coerced", name+" is null; treated as absent", name)
			delete(value, name)
		}
	}

	var payload map[string]any
	raw, payloadPresent := value["payload"]
	if payloadPresent {
		if object, ok := raw.(map[string]any); ok {
			payload = object
		} else {
			d.det.remap(path("payload"), path("payload", "value"))
			payload = map[string]any{"value": raw}
			d.placed["value"] = true
			d.warn("payload_wrapped", `payload was not an object; wrapped as {"value": ...}`, "payload")
		}
	} else {
		payload = map[string]any{}
	}

	var unknown []string
	for name := range value {
		if !isEnvelopeMember[name] {
			unknown = append(unknown, name)
		}
	}
	slices.Sort(unknown)
	for _, name := range unknown {
		hint := ""
		if lower := schema.LowerSimple(name); isEnvelopeMember[lower] {
			hint = "; did you mean " + lower
		}
		d.place(payload, name, value[name], "moved_to_payload",
			name+" is not an envelope member; moved into payload"+hint, path(name))
	}
	if !payloadPresent {
		d.warn("payload_inferred", "payload was absent; built from the members the envelope does not know", "payload")
	}

	kindInferred := true
	if s, ok := value["kind"].(string); ok {
		if env.Kind = schema.Token(s); env.Kind != "" {
			kindInferred = false
		}
	}
	if kindInferred {
		d.warn("missing_kind", "kind is missing, empty or not a string; stored as unknown", "kind")
		env.Kind = "unknown"
	}

	env.SchemaVersion = 1
	if raw, ok := value["schema_version"]; ok {
		if v, ok := parseVersion(raw); ok {
			env.SchemaVersion = v
		} else {
			d.warn("schema_version_defaulted", "schema_version is not a positive integer; defaulted to 1", "schema_version")
		}
	}

	for _, name := range stringMembers {
		raw, ok := value[name]
		if !ok {
			continue
		}
		s, isString := raw.(string)
		if !isString {
			s = string(canonjson.Marshal(raw))
			d.det.collapse(path(name))
			d.warn("coerced", name+" was not a string; encoded as canonical JSON", name)
		}
		rule := rules[name]
		s = schema.Trim(s)
		if name == "summary" {
			s = schema.NewlinesToSpaces(s)
		}
		if rule.token {
			s = schema.Token(s)
		}
		if rule.limit > 0 {
			var cut bool
			if s, cut = schema.TruncateBytes(s, rule.limit); cut {
				d.warn("truncated", fmt.Sprintf("%s cut to %d bytes", name, rule.limit), name)
				if !rule.token {
					// docs/implementation-rules/pkg-envelope.md#import-re-decodes-stored-envelopes
					s = schema.Trim(s)
				}
			}
		}
		if s == "" {
			continue
		}
		switch name {
		case "key":
			env.Key = s
		case "summary":
			env.Summary = s
		case "machine":
			env.Machine = s
		case "model":
			env.Model = s
		case "harness":
			env.Harness = s
		case "project":
			env.Project = s
		}
	}

	context := map[string]any{}
	if raw, ok := value["context"]; ok {
		if object, ok := raw.(map[string]any); ok {
			context = maps.Clone(object)
		} else {
			d.place(payload, "context_raw", raw, "moved_to_payload",
				"context was not an object; moved to payload.context_raw", path("context"))
		}
	}

	if raw, ok := value["occurred_at"]; ok {
		text, isString := raw.(string)
		if !isString {
			text = string(canonjson.Marshal(raw))
			d.det.collapse(path("occurred_at"))
		}
		if stored, ok := schema.NormalizeDateTime(text); ok {
			env.OccurredAt = stored
			if !isString {
				d.warn("coerced", "occurred_at was not a string", "occurred_at")
			}
		} else {
			if _, taken := context["occurred_at_raw"]; taken {
				d.det.detach(path("context", "occurred_at_raw"))
				d.warn("duplicate_key", "context.occurred_at_raw replaced", "context", "occurred_at_raw")
			}
			d.det.remap(path("occurred_at"), path("context", "occurred_at_raw"))
			context["occurred_at_raw"] = text
			if !isString {
				d.warn("coerced", "occurred_at was not a string", "context", "occurred_at_raw")
			}
			d.warn("invalid_format", "occurred_at is not an RFC 3339 date-time; kept as context.occurred_at_raw", "context", "occurred_at_raw")
		}
	}

	if len(context) > contextEntries {
		keys := slices.Sorted(maps.Keys(context))
		overflow := make(map[string]any, len(keys)-contextEntries)
		for _, k := range keys[contextEntries:] {
			overflow[k] = context[k]
			delete(context, k)
		}
		at := d.place(payload, "context_overflow", overflow, "truncated",
			fmt.Sprintf("context has more than %d entries; the rest moved to payload.context_overflow", contextEntries), nil)
		for k := range overflow {
			d.det.remap(path("context", k), append(slices.Clone(at), k))
		}
	}
	if len(context) > 0 {
		env.Context = make(map[string]string, len(context))
		for k, raw := range context {
			s, isString := raw.(string)
			if !isString {
				s = string(canonjson.Marshal(raw))
				d.det.collapse(path("context", k))
				d.warn("coerced", "context values are strings; encoded as canonical JSON", "context", k)
			}
			var cut bool
			if s, cut = schema.TruncateBytes(s, contextValueBytes); cut {
				d.warn("truncated", fmt.Sprintf("context value cut to %d bytes", contextValueBytes), "context", k)
			}
			env.Context[k] = s
		}
	}

	env.Payload = payload
	return env, kindInferred
}

func (d *decoder) place(payload map[string]any, name string, value any, code, message string, from []string) []string {
	var at []string
	if _, taken := payload[name]; !taken {
		at = path("payload", name)
		payload[name] = value
		d.placed[name] = true
	} else {
		moved, exists := payload["moved"]
		object, isObject := moved.(map[string]any)
		if exists && !isObject {
			d.det.remap(path("payload", "moved"), path("payload", "moved", "value"))
			object = map[string]any{"value": moved}
			payload["moved"] = object
			d.warn("payload_wrapped", "payload.moved is reserved and was not an object; wrapped", "payload", "moved")
		}
		if !exists {
			object = map[string]any{}
			payload["moved"] = object
		}
		at = path("payload", "moved", name)
		if _, dup := object[name]; dup {
			d.det.detach(at)
			d.warn("duplicate_key", "payload.moved."+name+" replaced", at...)
		}
		object[name] = value
		d.placed["moved"] = true
	}
	if from != nil {
		d.det.remap(from, at)
	}
	d.warn(code, message, at...)
	return at
}

func parseVersion(raw any) (uint64, bool) {
	n, ok := raw.(json.Number)
	if !ok || len(n) > 16 || !versionSpelling.MatchString(string(n)) {
		return 0, false
	}
	v, err := strconv.ParseUint(string(n), 10, 64)
	if err != nil || v > schemaVersionMax {
		return 0, false
	}
	return v, true
}

func path(tokens ...string) []string { return tokens }
