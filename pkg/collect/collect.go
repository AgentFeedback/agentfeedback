package collect

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type Options struct {
	Dir  string
	Home string
	// docs/security.md#what-gets-stored
	Getenv          func(string) string
	LookPath        func(string) (string, error)
	Hostname        func() (string, error)
	HarnessOverride string
	ClientVersion   string
	WithCwd         bool
	Context         map[string]string
	Drop            []string
	GitTimeout      time.Duration
}

type Result struct {
	Project string            `json:"project,omitempty"`
	Machine string            `json:"machine,omitempty"`
	Harness string            `json:"harness,omitempty"`
	Model   string            `json:"model,omitempty"`
	Context map[string]string `json:"context"`
}

var NonCodeKeys = []string{"app", "workspace", "url", "channel", "task_id", "workflow"}

type envVar struct {
	name, key string
}

type harness struct {
	name    string
	markers []string
	// docs/implementation-rules/pkg-collect.md#harness-detection
	vars  []envVar
	model string
}

// docs/implementation-rules/pkg-collect.md#harness-detection
var harnesses = []harness{
	{name: "omp", markers: []string{"PI_CODING_AGENT_DIR", "OMP_PROFILE"}, vars: []envVar{{"OMP_PROFILE", "profile"}}},
	{name: "pi", markers: []string{"PI_CODING_AGENT"}, vars: []envVar{{"PI_PROFILE", "profile"}}, model: "PI_MODEL"},
	{name: "opencode-v2", markers: []string{"OPENCODE_SESSION_ID"}, vars: []envVar{{"OPENCODE_SESSION_ID", "session_id"}}, model: "OPENCODE_MODEL"},
	{name: "opencode-v1", markers: []string{"OPENCODE"}, model: "OPENCODE_MODEL"},
	{name: "codex", markers: []string{"CODEX_SANDBOX", "CODEX_THREAD_ID"}, vars: []envVar{{"CODEX_THREAD_ID", "session_id"}}},
	{name: "omp", markers: []string{"OMPCODE"}, vars: []envVar{{"OMP_PROFILE", "profile"}}},
	{name: "claude-code", markers: []string{"CLAUDECODE"}, vars: []envVar{{"CLAUDE_CODE_SESSION_ID", "session_id"}, {"CLAUDE_EFFORT", "effort"}}},
	{name: "pi", markers: []string{"PI_MODEL"}, vars: []envVar{{"PI_PROFILE", "profile"}}, model: "PI_MODEL"},
	{name: "opencode-v1", markers: []string{"OPENCODE_MODEL"}, model: "OPENCODE_MODEL"},
}

func Collect(opts Options) Result {
	res := Result{Context: map[string]string{}}
	set := func(key, value string) {
		if value != "" {
			res.Context[key] = value
		}
	}
	dir := opts.Dir
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if opts.Home == "" {
		opts.Home, _ = os.UserHomeDir()
	}

	// docs/implementation-rules/pkg-collect.md#home-path-and-remotes
	folder := filepath.Base(dir)
	if opts.Home != "" && samePath(dir, opts.Home) {
		folder = "~"
	}
	set("folder", folder)
	res.Project = folder
	if r, ok := findRepo(dir); ok {
		if name := collectRepo(r, dir, opts, set); name != "" {
			res.Project = name
		}
	}

	set("os", runtime.GOOS)
	set("arch", runtime.GOARCH)
	if opts.ClientVersion != "" {
		set("client", "agentfeedback/"+opts.ClientVersion)
	}
	hostname := opts.Hostname
	if hostname == nil {
		hostname = os.Hostname
	}
	if h, err := hostname(); err == nil {
		res.Machine, _, _ = strings.Cut(h, ".")
	}

	res.Harness, res.Model = collectHarness(opts.Getenv, opts.HarnessOverride, set)

	if opts.WithCwd {
		set("cwd", dir)
	}
	for _, k := range NonCodeKeys {
		set(k, opts.Context[k])
	}
	for _, k := range opts.Drop {
		delete(res.Context, k)
	}

	return res
}

func collectRepo(r repo, dir string, opts Options, set func(string, string)) string {
	set("repo_root", tildePath(r.root, opts.Home))

	files := newFileSource(r)
	var src source = files
	var git *gitSource
	lookPath := opts.LookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	if path, err := lookPath("git"); err == nil {
		timeout := opts.GitTimeout
		if timeout <= 0 {
			timeout = DefaultGitTimeout
		}
		g := &gitSource{git: path, dir: dir, timeout: timeout}
		if g.probe(r) {
			git, src = g, fallbackSource{g: g, f: files}
		}
	}

	branch, commit := src.head()
	remote := ""
	if src.get("remote.origin.url") != "" {
		remote = "origin"
	} else if branch != "" {
		if br := src.get("branch." + branch + ".remote"); br != "" && br != "." {
			remote = br
		}
	}
	url := ""
	if remote != "" {
		url = ScrubRemote(src.get("remote." + remote + ".url"))
		set("git_remote", localRemote(url, opts.Home))
		set("git_default_branch", src.defaultBranch(remote))
	}
	set("git_branch", branch)
	set("git_commit", commit)
	if branch != "" {
		set("git_upstream", src.upstream(branch))
	}
	if tags := src.tags(commit); commit != "" && len(tags) > 0 {
		set("git_tag", tags[0])
	}
	// docs/implementation-rules/pkg-collect.md#running-git-safely
	if git != nil && !git.dead && files.statusSafe() {
		set("git_dirty", git.dirty())
	}

	return repoName(url)
}

// docs/implementation-rules/pkg-collect.md#harness-detection
func collectHarness(getenv func(string) string, override string, set func(string, string)) (name, model string) {
	if getenv == nil {
		return "", ""
	}
	for _, h := range harnesses {
		detected := false
		for _, m := range h.markers {
			if getenv(m) != "" {
				detected = true
				break
			}
		}
		if !detected {
			continue
		}
		for _, v := range h.vars {
			set(v.key, getenv(v.name))
		}
		if h.model != "" {
			model = getenv(h.model)
		}
		name = h.name

		break
	}
	set("session_id", getenv("AGENT_FEEDBACK_SESSION_ID"))
	agent := getenv("AI_AGENT")
	reported := override
	if reported == "" {
		reported = name
	}
	if reported != "" {
		agentHarness, _, _ := strings.Cut(agent, "_")
		for _, h := range harnesses {
			if h.name != reported && agentHarness == h.name {
				return name, model
			}
		}
	}
	set("agent", agent)

	return name, model
}

// docs/implementation-rules/pkg-collect.md#home-path-and-remotes
func ScrubRemote(remote string) string {
	if scheme, rest, ok := strings.Cut(remote, "://"); ok {
		authority, tail, hasPath := strings.Cut(rest, "/")
		if i := strings.LastIndex(authority, "@"); i >= 0 {
			authority = authority[i+1:]
		}
		if hasPath {
			tail = "/" + tail
		}
		remote = scheme + "://" + authority + tail
		remote, _, _ = strings.Cut(remote, "#")
		remote, _, _ = strings.Cut(remote, "?")

		return remote
	}
	remote, _, _ = strings.Cut(remote, "#")
	remote, _, _ = strings.Cut(remote, "?")
	if at := strings.Index(remote, "@"); at > 0 {
		user, rest := remote[:at], remote[at+1:]
		host, _, hasColon := strings.Cut(rest, ":")
		if hasColon && host != "" && !strings.ContainsAny(user, "/@:") && !strings.ContainsAny(host, "/") {
			return rest
		}
	}

	return remote
}

// docs/implementation-rules/pkg-collect.md#home-path-and-remotes
func localRemote(url, home string) string {
	if p, ok := strings.CutPrefix(url, "file://"); ok && filepath.IsAbs(p) {
		return "file://" + tildePath(p, home)
	}
	if filepath.IsAbs(url) {
		return tildePath(url, home)
	}

	return url
}

func repoName(url string) string {
	url = strings.TrimRight(url, "/")
	if i := strings.LastIndexAny(url, "/:"); i >= 0 {
		url = url[i+1:]
	}

	return strings.TrimSuffix(url, ".git")
}
