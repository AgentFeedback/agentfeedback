package schema

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"
)

const conformanceDir = "../../conformance"

type fixture struct {
	name     string
	body     map[string]any
	expected map[string]any
	stored   map[string]any
}

func parseBody(raw []byte) (map[string]any, string) {
	if !utf8.Valid(raw) {
		return nil, "invalid UTF-8 (decoder territory)"
	}
	if dup, found := firstDuplicateKey(raw); found {
		return nil, "duplicate member " + dup + " (decoder territory)"
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, "not JSON: " + err.Error()
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, "not an object"
	}
	return obj, ""
}

func readJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v map[string]any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return v
}

func loadFixtures(t *testing.T, sub, result string) []fixture {
	t.Helper()
	dirs, err := filepath.Glob(filepath.Join(conformanceDir, sub, "*"))
	if err != nil {
		t.Fatal(err)
	}
	var out []fixture
	for _, dir := range dirs {
		name := filepath.Join(sub, filepath.Base(dir))
		raw, err := os.ReadFile(filepath.Join(dir, "body.json"))
		if err != nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, result)); err != nil {
			continue
		}
		body, why := parseBody(raw)
		if why != "" {
			t.Logf("skip %s: %s", name, why)
			continue
		}
		out = append(out, fixture{
			name:     name,
			body:     body,
			expected: readJSON(t, filepath.Join(dir, "expected.json")),
			stored:   readJSON(t, filepath.Join(dir, result)),
		})
	}
	if len(out) == 0 {
		t.Fatalf("no fixtures under %s", sub)
	}
	return out
}

func allDecodeFixtures(t *testing.T) []fixture {
	t.Helper()
	return append(loadFixtures(t, "decode/rows", "stored.json"), loadFixtures(t, "decode/interactions", "stored.json")...)
}

func normaliseMember(name, s string) string {
	rule, _ := Envelope().Property(name)
	s = Trim(s)
	if name == "summary" {
		s = NewlinesToSpaces(s)
	}
	if rule.Normalize() == "token" {
		s = Token(s)
	}
	if rule.MaxBytes() > 0 && rule.OnViolation() == "truncate" {
		var cut bool
		if s, cut = TruncateBytes(s, rule.MaxBytes()); cut && rule.Normalize() != "token" {
			s = Trim(s)
		}
	}
	return s
}

func TestConformanceNormalisationVectors(t *testing.T) {
	t.Parallel()
	fixtures := append(loadFixtures(t, "hash", "canonical.json"), allDecodeFixtures(t)...)
	members := []string{"kind", "key", "summary", "machine", "model", "harness", "project"}
	checked := 0
	for _, f := range fixtures {
		t.Run(f.name, func(t *testing.T) {
			for _, name := range members {
				sent, ok := f.body[name].(string)
				if !ok {
					continue
				}
				if name == "key" && strings.HasPrefix(f.name, "hash/") {
					continue
				}
				got := normaliseMember(name, sent)
				want, present := f.stored[name].(string)
				if name == "kind" && got == "" {
					want, present = "", false
				}
				if got == "" && present && name == "kind" && want == "unknown" {
					present = false
				}
				if !present {
					if got != "" {
						t.Errorf("%s: normalised %q but the stored form omits it", name, got)
					}
					continue
				}
				if got != want {
					t.Errorf("%s: normalised %q, stored %q", name, got, want)
				}
				checked++
			}
		})
	}
	if checked == 0 {
		t.Fatal("no vectors checked")
	}
}

func TestConformanceOccurredAt(t *testing.T) {
	t.Parallel()
	checked := 0
	for _, f := range allDecodeFixtures(t) {
		sent, ok := f.body["occurred_at"].(string)
		if !ok {
			continue
		}
		t.Run(f.name, func(t *testing.T) {
			got, parsed := NormalizeDateTime(sent)
			stored, present := f.stored["occurred_at"].(string)
			contextRule := Envelope()
			contextRule, _ = contextRule.Property("context")
			wantRaw, _ := TruncateBytes(sent, contextRule.AdditionalProperties().MaxBytes())
			context, _ := f.stored["context"].(map[string]any)
			raw, kept := context["occurred_at_raw"].(string)
			if !kept {
				storedPayload, _ := f.stored["payload"].(map[string]any)
				overflow, _ := storedPayload["context_overflow"].(map[string]any)
				raw, kept = overflow["occurred_at_raw"].(string)
			}
			switch {
			case parsed && (!present || stored != got):
				t.Fatalf("parsed %q as %q; stored form has %q (%v)", sent, got, stored, present)
			case !parsed && present:
				t.Fatalf("did not parse %q; stored form has %q", sent, stored)
			case !parsed && (!kept || raw != wantRaw):
				t.Fatalf("did not parse %q; stored context.occurred_at_raw is %q (%v)", sent, raw, kept)
			}
			checked++
		})
	}
	if checked == 0 {
		t.Fatal("no occurred_at vectors checked")
	}
}

var envelopeMembers = map[string]bool{
	"kind": true, "schema_version": true, "key": true, "summary": true, "machine": true, "model": true,
	"harness": true, "project": true, "occurred_at": true, "context": true, "payload": true,
}

var guideCodes = map[string]bool{
	"unknown_field": true, "type_mismatch": true, "out_of_range": true, "too_long": true,
	"invalid_format": true, "no_schema": true, "unknown_schema_version": true, "missing_recommended": true,
}

var versionRe = regexp.MustCompile(`^[1-9][0-9]{0,15}$`)

func TestConformanceKindSchemaGuides(t *testing.T) {
	t.Parallel()
	checked := 0
	for _, f := range allDecodeFixtures(t) {
		f := f
		kind, _ := f.body["kind"].(string)
		payload, isObject := f.body["payload"].(map[string]any)
		version := uint64(1)
		if sv, present := f.body["schema_version"]; present {
			n, isNum := sv.(json.Number)
			if !isNum || !versionRe.MatchString(string(n)) {
				continue
			}
			if err := json.Unmarshal([]byte(n), &version); err != nil || version > 1<<53-1 {
				continue
			}
		}
		if Token(kind) == "" || !isObject {
			continue
		}
		if ctx, present := f.body["context"]; present {
			if m, ok := ctx.(map[string]any); !ok || len(m) >= 32 {
				continue
			}
		}
		shaped := true
		for name := range f.body {
			if !envelopeMembers[name] {
				shaped = false
			}
		}
		if !shaped {
			continue
		}
		if cut := func() bool {
			warnings, _ := f.expected["warnings"].([]any)
			for _, w := range warnings {
				if m, ok := w.(map[string]any); ok && m["code"] == "warnings_truncated" {
					return true
				}
			}
			return false
		}(); cut {
			t.Logf("skip %s: the warnings are cut after the guide ran (decoder territory)", f.name)
			continue
		}
		t.Run(f.name, func(t *testing.T) {
			got := keys(Validate(Token(kind), version, payload, nil))
			var want []string
			warnings, _ := f.expected["warnings"].([]any)
			for _, w := range warnings {
				m := w.(map[string]any)
				code, pointer := m["code"].(string), m["pointer"].(string)
				inPayload := strings.HasPrefix(pointer, "/payload/")
				lookup := code == "no_schema" || code == "unknown_schema_version"
				if (guideCodes[code] && inPayload) || lookup || (strings.HasPrefix(code, "duplicate_") && code != "duplicate_key") {
					want = append(want, code+" "+pointer)
				}
			}
			sort.Strings(want)
			if len(got) == 0 && len(want) == 0 {
				got, want = nil, nil
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("guide details = %v, want %v", got, want)
			}
			if after, stored := sortedJSON(t, payload), sortedJSON(t, f.stored["payload"]); after != stored {
				t.Fatalf("payload after guide = %s, stored %s", after, stored)
			}
			checked++
		})
	}
	if checked < 3 {
		t.Fatalf("only %d guide fixtures checked; expected the kind-schema fixtures at least", checked)
	}
}
