package collect

import (
	"path/filepath"
	"runtime"
	"strings"
)

var foldCase = runtime.GOOS == "darwin" || runtime.GOOS == "windows"

func FoldCase() bool { return foldCase }

func within(p, base string, fold bool) bool {
	p, base = filepath.Clean(p), filepath.Clean(base)
	if fold {
		p, base = strings.ToLower(p), strings.ToLower(base)
	}
	if p == base {
		return true
	}
	if !strings.HasSuffix(base, string(filepath.Separator)) {
		base += string(filepath.Separator)
	}

	return strings.HasPrefix(p, base)
}

func forms(p string) []string {
	p = filepath.Clean(p)
	out := []string{p}
	if r, err := filepath.EvalSymlinks(p); err == nil && r != p {
		out = append(out, r)
	}

	return out
}

// docs/implementation-rules/pkg-collect.md#narrowing-rules
func withinAny(p, base string) bool {
	for _, pf := range forms(p) {
		for _, bf := range forms(base) {
			if within(pf, bf, foldCase) {
				return true
			}
		}
	}

	return false
}

// docs/implementation-rules/pkg-collect.md#narrowing-rules
func Within(dir, base string) bool { return withinAny(dir, base) }

// docs/implementation-rules/pkg-collect.md#narrowing-rules
func resolvedWithin(p, base string) bool {
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	for _, bf := range forms(base) {
		if within(p, bf, false) {
			return true
		}
	}

	return false
}

func tildePath(p, home string) string {
	if home == "" || !filepath.IsAbs(home) {
		return p
	}
	for _, pf := range forms(p) {
		for _, hf := range forms(home) {
			if !within(pf, hf, foldCase) {
				continue
			}
			// docs/implementation-rules/pkg-collect.md#narrowing-rules
			rel := strings.TrimLeft(filepath.Clean(pf)[len(filepath.Clean(hf)):], string(filepath.Separator))
			if rel == "" {
				return "~"
			}

			return "~" + string(filepath.Separator) + rel
		}
	}

	return p
}

func expandHome(p, home string) (string, bool) {
	switch {
	case p == "~":
		return home, home != ""
	case strings.HasPrefix(p, "~/") || strings.HasPrefix(p, "~"+string(filepath.Separator)):
		return filepath.Join(home, p[2:]), home != ""
	case strings.HasPrefix(p, "~"):
		return p, false
	}

	return p, true
}
