package collect

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// docs/implementation-rules/pkg-collect.md#running-git-safely
const DefaultGitTimeout = 2 * time.Second

type repo struct {
	root      string
	gitDir    string
	commonDir string
}

func findRepo(dir string) (repo, bool) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return repo{}, false
	}
	for d := dir; ; {
		if gitDir, ok := gitDirAt(filepath.Join(d, ".git")); ok {
			r := repo{root: d, gitDir: gitDir, commonDir: gitDir}
			if b, err := readMeta(filepath.Join(gitDir, "commondir"), maxMetaBytes, false); err == nil {
				c := strings.TrimSpace(string(b))
				if !filepath.IsAbs(c) {
					c = filepath.Join(gitDir, c)
				}
				r.commonDir = filepath.Clean(c)
			}

			return r, true
		}
		parent := filepath.Dir(d)
		if parent == d {
			return repo{}, false
		}
		d = parent
	}
}

func gitDirAt(p string) (string, bool) {
	info, err := os.Stat(p)
	if err != nil {
		return "", false
	}
	gitDir := p
	if info.Mode().IsRegular() {
		b, err := readMeta(p, maxMetaBytes, false)
		if err != nil {
			return "", false
		}
		line, _, _ := strings.Cut(string(b), "\n")
		target, ok := strings.CutPrefix(strings.TrimSpace(line), "gitdir:")
		if !ok {
			return "", false
		}
		gitDir = strings.TrimSpace(target)
		if !filepath.IsAbs(gitDir) {
			gitDir = filepath.Join(filepath.Dir(p), gitDir)
		}
	} else if !info.IsDir() {
		return "", false
	}
	gitDir = filepath.Clean(gitDir)
	if info, err := os.Stat(filepath.Join(gitDir, "HEAD")); err != nil || !info.Mode().IsRegular() {
		return "", false
	}

	return gitDir, true
}

// docs/implementation-rules/pkg-collect.md#git-and-the-file-parser-agree
type source interface {
	head() (branch, commit string)
	get(key string) string
	upstream(branch string) string
	tags(commit string) []string
	defaultBranch(remote string) string
}

type gitSource struct {
	git     string
	dir     string
	timeout time.Duration
	// docs/implementation-rules/pkg-collect.md#running-git-safely
	dead bool
}

var errGitDead = errors.New("git timed out earlier in this collection")

// docs/implementation-rules/pkg-collect.md#running-git-safely
const gitWaitDelay = 250 * time.Millisecond

// docs/implementation-rules/pkg-collect.md#running-git-safely
func (g *gitSource) run(args ...string) (string, error) {
	if g.dead {
		return "", errGitDead
	}
	ctx, cancel := context.WithTimeout(context.Background(), g.timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, g.git, append([]string{"-c", "core.fsmonitor=false"}, args...)...)
	cmd.Dir = g.dir
	cmd.WaitDelay = gitWaitDelay
	env := slices.DeleteFunc(cmd.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "GIT_") })
	cmd.Env = append(env, "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	cmd.Stdin = nil
	cmd.Stderr = nil
	out, err := cmd.Output()
	if ctx.Err() != nil {
		g.dead = true

		return "", errGitDead
	}
	if err != nil {
		return "", err
	}

	return strings.TrimRight(string(out), "\n"), nil
}

// docs/implementation-rules/pkg-collect.md#running-git-safely
func (g *gitSource) probe(r repo) bool {
	out, err := g.run("rev-parse", "--absolute-git-dir", "--show-toplevel")
	if err != nil {
		return false
	}
	gitDir, top, ok := strings.Cut(out, "\n")

	return ok && samePath(gitDir, r.gitDir) && samePath(top, r.root)
}

func samePath(a, b string) bool {
	for _, af := range forms(a) {
		for _, bf := range forms(b) {
			if within(af, bf, foldCase) && within(bf, af, foldCase) {
				return true
			}
		}
	}

	return false
}

// docs/implementation-rules/pkg-collect.md#running-git-safely

func (g *gitSource) head() (string, string) {
	branch := ""
	if full, err := g.run("symbolic-ref", "-q", "HEAD"); err == nil {
		branch, _ = strings.CutPrefix(full, "refs/heads/")
		if branch == full {
			branch = ""
		}
	}
	commit, _ := g.run("rev-parse", "-q", "--verify", "HEAD^{commit}")

	return branch, commit
}

func (g *gitSource) get(key string) string {
	v, _ := g.run("config", "--local", "--no-includes", "--get", key)

	return v
}

func (g *gitSource) upstream(string) string {
	full, err := g.run("rev-parse", "--symbolic-full-name", "@{upstream}")
	if err != nil {
		return ""
	}
	for _, prefix := range []string{"refs/remotes/", "refs/heads/"} {
		if short, ok := strings.CutPrefix(full, prefix); ok {
			return short
		}
	}

	return ""
}

func (g *gitSource) tags(string) []string {
	out, err := g.run("for-each-ref", "--points-at", "HEAD", "--format=%(refname)", "refs/tags")
	if err != nil || out == "" {
		return nil
	}
	var tags []string
	for full := range strings.SplitSeq(out, "\n") {
		if short, ok := strings.CutPrefix(full, "refs/tags/"); ok && short != "" {
			tags = append(tags, short)
		}
	}
	slices.Sort(tags)

	return tags
}

func (g *gitSource) defaultBranch(remote string) string {
	prefix := "refs/remotes/" + remote + "/"
	if !validRefName(prefix + "HEAD") {
		return ""
	}
	full, err := g.run("symbolic-ref", "-q", prefix+"HEAD")
	if err != nil {
		return ""
	}
	branch, ok := strings.CutPrefix(full, prefix)
	if !ok {
		return ""
	}

	return branch
}

// docs/implementation-rules/pkg-collect.md#running-git-safely
func (g *gitSource) dirty() string {
	out, err := g.run("status", "--porcelain", "--untracked-files=normal")
	switch {
	case err != nil:
		return ""
	case out != "":
		return "true"
	}

	return "false"
}

// docs/implementation-rules/pkg-collect.md#running-git-safely
type fallbackSource struct {
	g *gitSource
	f *fileSource
}

func (s fallbackSource) head() (string, string) {
	if b, c := s.g.head(); !s.g.dead {
		return b, c
	}

	return s.f.head()
}

func (s fallbackSource) get(key string) string {
	if v := s.g.get(key); !s.g.dead {
		return v
	}

	return s.f.get(key)
}

func (s fallbackSource) upstream(branch string) string {
	if v := s.g.upstream(branch); !s.g.dead {
		return v
	}

	return s.f.upstream(branch)
}

func (s fallbackSource) tags(commit string) []string {
	if v := s.g.tags(commit); !s.g.dead {
		return v
	}

	return s.f.tags(commit)
}

func (s fallbackSource) defaultBranch(remote string) string {
	if v := s.g.defaultBranch(remote); !s.g.dead {
		return v
	}

	return s.f.defaultBranch(remote)
}

type fileSource struct {
	r      repo
	config map[string]string
	// docs/implementation-rules/pkg-collect.md#running-git-safely
	configOK bool
	packed   map[string]packedRef
}

type packedRef struct {
	sha, peeled string
}

const maxRefDepth = 5

func newFileSource(r repo) *fileSource {
	f := &fileSource{r: r, configOK: true, packed: parsePackedRefs(filepath.Join(r.commonDir, "packed-refs"))}
	f.config, f.configOK = parseConfig(filepath.Join(r.commonDir, "config"))
	if wt, ok := parseConfig(filepath.Join(r.gitDir, "config.worktree")); ok {
		for k, v := range wt {
			f.config[k] = v
		}
	} else {
		f.configOK = false
	}

	return f
}

// docs/implementation-rules/pkg-collect.md#running-git-safely
func (f *fileSource) statusSafe() bool {
	if !f.configOK {
		return false
	}
	for k := range f.config {
		if strings.HasPrefix(k, "filter.") || strings.HasPrefix(k, "include.") || strings.HasPrefix(k, "includeif.") {
			return false
		}
	}

	return true
}

// docs/implementation-rules/pkg-collect.md#bounded-regular-file-reads
func validRefName(name string) bool {
	if name == "HEAD" {
		return true
	}
	if !strings.HasPrefix(name, "refs/") || strings.ContainsAny(name, "\\\x00") {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}

	return true
}

func (f *fileSource) readRef(name string) (string, bool) {
	if !validRefName(name) {
		return "", false
	}
	dir := f.r.commonDir
	if name == "HEAD" {
		dir = f.r.gitDir
	}
	if b, err := readMeta(filepath.Join(dir, filepath.FromSlash(name)), maxMetaBytes, false); err == nil {
		return strings.TrimSpace(string(b)), true
	}
	if p, ok := f.packed[name]; ok {
		return p.sha, true
	}

	return "", false
}

func (f *fileSource) resolve(name string) string {
	for range maxRefDepth {
		v, ok := f.readRef(name)
		if !ok {
			return ""
		}
		target, sym := strings.CutPrefix(v, "ref:")
		if !sym {
			if isSHA(v) {
				return v
			}

			return ""
		}
		name = strings.TrimSpace(target)
	}

	return ""
}

func (f *fileSource) head() (string, string) {
	v, ok := f.readRef("HEAD")
	if !ok {
		return "", ""
	}
	branch := ""
	if target, sym := strings.CutPrefix(v, "ref:"); sym {
		target = strings.TrimSpace(target)
		if validRefName(target) {
			branch, _ = strings.CutPrefix(target, "refs/heads/")
			if branch == target {
				branch = ""
			}
		}
	}

	return branch, f.resolve("HEAD")
}

func (f *fileSource) get(key string) string {
	return f.config[configKey(key)]
}

func (f *fileSource) upstream(branch string) string {
	remote := f.get("branch." + branch + ".remote")
	merged, ok := strings.CutPrefix(f.get("branch."+branch+".merge"), "refs/heads/")
	if remote == "" || !ok || merged == "" {
		return ""
	}
	short, tracking := remote+"/"+merged, "refs/remotes/"+remote+"/"+merged
	if remote == "." {
		short, tracking = merged, "refs/heads/"+merged
	}
	if !validRefName(tracking) || f.resolve(tracking) == "" {
		return ""
	}

	return short
}

// docs/implementation-rules/pkg-collect.md#git-and-the-file-parser-agree
func (f *fileSource) tags(commit string) []string {
	if commit == "" {
		return nil
	}
	values := map[string]string{}
	peeled := map[string]string{}
	for name, p := range f.packed {
		if short, ok := strings.CutPrefix(name, "refs/tags/"); ok {
			values[short] = p.sha
			if p.peeled != "" {
				peeled[short] = p.peeled
			}
		}
	}
	tagsDir := filepath.Join(f.r.commonDir, "refs", "tags")
	_ = filepath.WalkDir(tagsDir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, err := readMeta(p, maxMetaBytes, false)
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(tagsDir, p)
		if err != nil {
			return nil
		}
		short := filepath.ToSlash(rel)
		values[short] = strings.TrimSpace(string(b))
		delete(peeled, short)
		return nil
	})

	var out []string
	for short, sha := range values {
		target, ok := peeled[short]
		if !ok {
			target = f.peel(sha)
		}
		if target == commit {
			out = append(out, short)
		}
	}
	slices.Sort(out)

	return out
}

func (f *fileSource) peel(sha string) string {
	for range maxRefDepth {
		if !isSHA(sha) {
			return ""
		}
		kind, body, ok := f.readLooseObject(sha)
		if !ok || kind != "tag" {
			return sha
		}
		object, typ := tagTarget(body)
		if object == "" {
			return ""
		}
		if typ != "tag" {
			return object
		}
		sha = object
	}

	return ""
}

// docs/implementation-rules/pkg-collect.md#bounded-regular-file-reads
func (f *fileSource) readLooseObject(sha string) (kind string, body []byte, ok bool) {
	raw, err := readMeta(filepath.Join(f.r.commonDir, "objects", sha[:2], sha[2:]), maxMetaBytes, false)
	if err != nil {
		return "", nil, false
	}
	z, err := zlib.NewReader(bytes.NewReader(raw))
	if err != nil {
		return "", nil, false
	}
	defer func() { _ = z.Close() }()
	data, err := io.ReadAll(io.LimitReader(z, 64<<10))
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", nil, false
	}
	header, body, found := bytes.Cut(data, []byte{0})
	if !found {
		return "", nil, false
	}
	kind, _, _ = strings.Cut(string(header), " ")

	return kind, body, true
}

func tagTarget(body []byte) (object, typ string) {
	for line := range strings.SplitSeq(string(body), "\n") {
		if line == "" {
			break
		}
		if v, ok := strings.CutPrefix(line, "object "); ok {
			object = v
		} else if v, ok := strings.CutPrefix(line, "type "); ok {
			typ = v
		}
	}
	if !isSHA(object) {
		return "", ""
	}

	return object, typ
}

func (f *fileSource) defaultBranch(remote string) string {
	prefix := "refs/remotes/" + remote + "/"
	v, ok := f.readRef(prefix + "HEAD")
	if !ok {
		return ""
	}
	target, ok := strings.CutPrefix(v, "ref:")
	if !ok {
		return ""
	}
	branch, ok := strings.CutPrefix(strings.TrimSpace(target), prefix)
	if !ok || !validRefName(prefix+branch) {
		return ""
	}

	return branch
}

func isSHA(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}

	return true
}

func parsePackedRefs(path string) map[string]packedRef {
	refs := map[string]packedRef{}
	b, err := readMeta(path, maxPackedBytes, false)
	if err != nil {
		return refs
	}
	last := ""
	for line := range strings.SplitSeq(string(b), "\n") {
		line = strings.TrimRight(line, "\r")
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
			continue
		case strings.HasPrefix(line, "^"):
			if p, ok := refs[last]; ok && isSHA(line[1:]) {
				p.peeled = line[1:]
				refs[last] = p
			}
		default:
			sha, name, ok := strings.Cut(line, " ")
			if ok && isSHA(sha) && validRefName(name) {
				refs[name] = packedRef{sha: sha}
				last = name
			}
		}
	}

	return refs
}

func configKey(key string) string {
	first := strings.Index(key, ".")
	last := strings.LastIndex(key, ".")
	if first < 0 || first == last {
		return strings.ToLower(key)
	}

	return strings.ToLower(key[:first]) + "." + key[first+1:last] + "." + strings.ToLower(key[last+1:])
}

// docs/implementation-rules/pkg-collect.md#running-git-safely
func parseConfig(path string) (cfg map[string]string, ok bool) {
	cfg = map[string]string{}
	data, err := readMeta(path, maxMetaBytes, false)
	if errors.Is(err, os.ErrNotExist) {
		return cfg, true
	}
	if err != nil {
		return cfg, false
	}
	section := ""
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64<<10), maxMetaBytes)
	pending := ""
	for sc.Scan() {
		raw := pending + sc.Text()
		pending = ""
		if strings.HasSuffix(raw, `\`) && !strings.HasSuffix(raw, `\\`) {
			pending = strings.TrimSuffix(raw, `\`)
			continue
		}
		line := strings.TrimSpace(raw)
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if line[0] == '[' {
			end := headerEnd(line)
			if end < 0 {
				section = ""
				continue
			}
			section = parseSection(line[1:end])
			line = strings.TrimSpace(line[end+1:])
			if line == "" || line[0] == '#' || line[0] == ';' {
				continue
			}
		}
		if section == "" {
			continue
		}
		name, value, hasValue := strings.Cut(line, "=")
		name = strings.ToLower(strings.TrimSpace(name))
		if !hasValue {
			cfg[section+"."+name] = "true"
			continue
		}
		cfg[section+"."+name] = parseValue(value)
	}
	if sc.Err() != nil {
		return map[string]string{}, false
	}

	return cfg, true
}

func headerEnd(line string) int {
	inQuote := false
	for i := 1; i < len(line); i++ {
		switch c := line[i]; {
		case c == '\\' && inQuote:
			i++
		case c == '"':
			inQuote = !inQuote
		case c == ']' && !inQuote:
			return i
		}
	}

	return -1
}

func parseSection(s string) string {
	s = strings.TrimSpace(s)
	name, sub, quoted := strings.Cut(s, " ")
	if !quoted {
		if n, legacy, ok := strings.Cut(s, "."); ok {
			return strings.ToLower(n) + "." + strings.ToLower(legacy)
		}

		return strings.ToLower(s)
	}
	sub = strings.TrimSpace(sub)
	sub = strings.TrimSuffix(strings.TrimPrefix(sub, `"`), `"`)
	sub = strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(sub)

	return strings.ToLower(name) + "." + sub
}

func parseValue(v string) string {
	var b strings.Builder
	inQuote := false
	pendingSpace := ""
	v = strings.TrimSpace(v)
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case c == '\\' && i+1 < len(v):
			i++
			b.WriteString(pendingSpace)
			pendingSpace = ""
			switch v[i] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'b':
				b.WriteByte('\b')
			default:
				b.WriteByte(v[i])
			}
		case c == '"':
			inQuote = !inQuote
		case !inQuote && (c == '#' || c == ';'):
			return b.String()
		case !inQuote && (c == ' ' || c == '\t'):
			pendingSpace += string(c)
		default:
			b.WriteString(pendingSpace)
			pendingSpace = ""
			b.WriteByte(c)
		}
	}

	return b.String()
}
