package scrub

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
)

// docs/implementation-rules/pkg-scrub.md#idempotence
const markerPrefix = "[REDACTED:"

func Marker(class string) string { return markerPrefix + class + "]" }

type Counts map[string]int

func (c Counts) Add(o Counts) {
	for k, v := range o {
		c[k] += v
	}
}

func (c Counts) Total() int {
	n := 0
	for _, v := range c {
		n += v
	}

	return n
}

func (c Counts) String() string {
	names := make([]string, 0, len(c))
	for k, v := range c {
		if v > 0 {
			names = append(names, k)
		}
	}
	sort.Strings(names)
	parts := make([]string, len(names))
	for i, k := range names {
		parts[i] = fmt.Sprintf("%s %d", k, c[k])
	}

	return strings.Join(parts, ", ")
}

type rule struct {
	class     string
	res       []*regexp.Regexp
	groups    []int
	nameGroup int
}

var (
	envName    = regexp.MustCompile(`(?:^|_)[A-Z0-9]*(?:KEY|TOKEN|SECRET|PASSWORD|PASSWD|CREDENTIALS?|AUTH|PRIVATE)(?:_|$)`)
	secretName = regexp.MustCompile(`(?i)^[A-Za-z0-9_.-]*(?:password|passwd|client_secret|secret|auth_token|token|api[_-]?key|access_key|private_key)$`)
	markerRe   = regexp.MustCompile(`^\[REDACTED:[a-z_]+\]$`)
	varRefRe   = regexp.MustCompile(`^\$\{?[A-Z_][A-Z0-9_]*\}?$`)
)

var rules = []rule{
	{class: "private_key", res: []*regexp.Regexp{
		regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?(?:-----END [A-Z0-9 ]*PRIVATE KEY-----|\z)`)}},
	{class: "jwt", res: []*regexp.Regexp{
		regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{5,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`)}},
	{class: "aws_access_key", res: []*regexp.Regexp{
		regexp.MustCompile(`\b(?:AKIA|ASIA|ABIA|ACCA)[A-Z0-9]{16}\b`)}},
	{class: "gcp_api_key", res: []*regexp.Regexp{
		regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}`)}},
	{class: "github_token", res: []*regexp.Regexp{
		regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{36,}`),
		regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{22,}`)}},
	{class: "gitlab_token", res: []*regexp.Regexp{
		regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}`)}},
	{class: "slack_token", res: []*regexp.Regexp{
		regexp.MustCompile(`\bxox[abposr]-[A-Za-z0-9-]{10,}`)}},
	{class: "stripe_key", res: []*regexp.Regexp{
		regexp.MustCompile(`\b[sr]k_(?:live|test)_[A-Za-z0-9]{16,}`)}},
	{class: "anthropic_key", res: []*regexp.Regexp{
		regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}`)}},
	{class: "openai_key", res: []*regexp.Regexp{
		regexp.MustCompile(`\bsk-(?:proj-)?[A-Za-z0-9_-]{20,}`)}},
	{class: "bearer_token", groups: []int{2}, res: []*regexp.Regexp{
		regexp.MustCompile(`(?i)\b(bearer\s+)([A-Za-z0-9._~+/=-]{16,})`)}},
	{class: "url_credentials", groups: []int{2}, res: []*regexp.Regexp{
		regexp.MustCompile(`\b([A-Za-z][A-Za-z0-9+.-]*://)([^\s/@:]+:[^\s/]+)@`)}},
	{class: "env_line", groups: []int{3, 4, 5}, nameGroup: 2, res: []*regexp.Regexp{
		regexp.MustCompile(`(?m)^((?:export )?([A-Z][A-Z0-9_]*)=)(?:"([^"\r\n]*)"|'([^'\r\n]*)'|([^\r\n]+))`)}},
	{class: "assignment", groups: []int{5, 6, 7}, res: []*regexp.Regexp{
		regexp.MustCompile(`(?i)(["']?)([A-Za-z0-9_.-]*(?:password|passwd|client_secret|secret|auth_token|token|api[_-]?key|access_key|private_key))(["']?)(\s*[:=]\s*)(?:"([^"\n]*)"|'([^'\n]*)'|([^\s"'&,;]+))`)}},
}

func Classes() []string {
	out := make([]string, len(rules))
	for i, r := range rules {
		out[i] = r.class
	}

	return out
}

// docs/implementation-rules/pkg-scrub.md#idempotence
func kept(v string) bool {
	return markerRe.MatchString(v) || varRefRe.MatchString(v)
}

func (r rule) replace(re *regexp.Regexp, s string) (string, int) {
	matches := re.FindAllStringSubmatchIndex(s, -1)
	if matches == nil {
		return s, 0
	}
	groups := r.groups
	if groups == nil {
		groups = []int{0}
	}
	var b strings.Builder
	last, n := 0, 0
	for _, m := range matches {
		if r.nameGroup > 0 && !envName.MatchString(s[m[2*r.nameGroup]:m[2*r.nameGroup+1]]) {
			continue
		}
		start, end := -1, -1
		for _, g := range groups {
			if m[2*g] >= 0 {
				start, end = m[2*g], m[2*g+1]

				break
			}
		}
		if start < 0 || start >= end || kept(s[start:end]) {
			continue
		}
		b.WriteString(s[last:start])
		b.WriteString(Marker(r.class))
		last = end
		n++
	}
	if n == 0 {
		return s, 0
	}
	b.WriteString(s[last:])

	return b.String(), n
}

func member(name, v string) (string, Counts) {
	if v != "" && secretName.MatchString(name) && !kept(v) {
		return Marker("assignment"), Counts{"assignment": 1}
	}

	return String(v)
}

func String(s string) (string, Counts) {
	counts := Counts{}
	for _, r := range rules {
		n := 0
		for _, re := range r.res {
			var k int
			s, k = r.replace(re, s)
			n += k
		}
		if n > 0 {
			counts[r.class] += n
		}
	}

	return s, counts
}

// docs/implementation-rules/pkg-scrub.md#token-level-json-scrubbing
func Tree(v any) Counts {
	counts := Counts{}
	switch t := v.(type) {
	case map[string]any:
		for k, e := range t {
			if s, ok := e.(string); ok {
				out, c := member(k, s)
				t[k] = out
				counts.Add(c)
			} else {
				counts.Add(Tree(e))
			}
		}
	case []any:
		for i, e := range t {
			if s, ok := e.(string); ok {
				out, c := String(s)
				t[i] = out
				counts.Add(c)
			} else {
				counts.Add(Tree(e))
			}
		}
	}

	return counts
}

type frame struct {
	object bool
	key    bool
	name   string
	n      int
}

// docs/implementation-rules/pkg-scrub.md#token-level-json-scrubbing
func JSON(raw []byte) ([]byte, Counts, error) {
	counts := Counts{}
	if !json.Valid(raw) {
		return nil, counts, errors.New("scrub: not one valid JSON value")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var buf bytes.Buffer
	var stack []frame
	sep := func() {
		if len(stack) == 0 {
			return
		}
		f := &stack[len(stack)-1]
		switch {
		case f.object && !f.key:
			buf.WriteByte(':')
		case f.n > 0:
			buf.WriteByte(',')
		}
	}
	done := func() {
		if len(stack) == 0 {
			return
		}
		f := &stack[len(stack)-1]
		if f.object && f.key {
			f.key = false

			return
		}
		f.key = f.object
		f.n++
	}
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, counts, err
		}
		switch t := tok.(type) {
		case json.Delim:
			switch t {
			case '{', '[':
				sep()
				buf.WriteByte(byte(t))
				stack = append(stack, frame{object: t == '{', key: t == '{'})
			default:
				stack = stack[:len(stack)-1]
				buf.WriteByte(byte(t))
				done()
			}
		case string:
			sep()
			if len(stack) > 0 && stack[len(stack)-1].object && stack[len(stack)-1].key {
				stack[len(stack)-1].name = t
				buf.Write(encodeString(t))
			} else {
				var out string
				var c Counts
				if len(stack) > 0 && stack[len(stack)-1].object {
					out, c = member(stack[len(stack)-1].name, t)
				} else {
					out, c = String(t)
				}
				counts.Add(c)
				buf.Write(encodeString(out))
			}
			done()
		case json.Number:
			sep()
			buf.WriteString(t.String())
			done()
		case bool:
			sep()
			if t {
				buf.WriteString("true")
			} else {
				buf.WriteString("false")
			}
			done()
		case nil:
			sep()
			buf.WriteString("null")
			done()
		}
	}
	if counts.Total() == 0 {
		return raw, counts, nil
	}

	return buf.Bytes(), counts, nil
}

// docs/implementation-rules/pkg-scrub.md#token-level-json-scrubbing
func encodeString(s string) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)

	return bytes.TrimRight(buf.Bytes(), "\n")
}
