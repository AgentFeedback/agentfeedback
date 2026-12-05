package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
)

const pointerAtom = `(?:docs/[A-Za-z0-9_./-]+|AGENT-INSTALL[A-Za-z0-9_-]*)\.md#[A-Za-z0-9_%-]+`

const rule = "docs/README.md, Writing docs, rule 15"

var (
	reDirective = regexp.MustCompile(`^//(go:[a-z]|nolint(:[A-Za-z0-9_,-]+)?$|lint:(ignore|file-ignore)\s|line\s|export\s|extern\s| \+build\s)|^/\*line\s`)
	reGenerated = regexp.MustCompile(`^// Code generated .* DO NOT EDIT\.$`)
	reLicense   = regexp.MustCompile(`^//\s*(?:Copyright\s|SPDX-License-Identifier:)`)
	rePointer   = regexp.MustCompile(`^//\s+` + pointerAtom + `(?:\s*,\s*` + pointerAtom + `)*\s*$`)
	reOutput    = regexp.MustCompile(`(?i)^//\s*(?:unordered\s+)?output:`)
)

// docs/implementation-rules/scripts.md#check-commentspy-and-commentcheck
func generated(f *ast.File) bool {
	for _, cg := range f.Comments {
		if cg.Pos() > f.Package {
			break
		}
		for _, c := range cg.List {
			if reGenerated.MatchString(c.Text) {
				return true
			}
		}
	}
	return false
}

// docs/implementation-rules/scripts.md#check-commentspy-and-commentcheck
func functional(path string, f *ast.File) map[*ast.CommentGroup]bool {
	keep := map[*ast.CommentGroup]bool{}
	for _, imp := range f.Imports {
		if imp.Path.Value != `"C"` {
			continue
		}
		for _, d := range f.Decls {
			if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.IMPORT && len(g.Specs) == 1 && g.Pos() <= imp.Pos() && imp.End() <= g.End() {
				if g.Doc != nil {
					keep[g.Doc] = true
				}
			}
		}
		if imp.Doc != nil {
			keep[imp.Doc] = true
		}
	}
	if !strings.HasSuffix(path, "_test.go") {
		return keep
	}
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Body == nil || !strings.HasPrefix(fn.Name.Name, "Example") {
			continue
		}
		if rest := strings.TrimPrefix(fn.Name.Name, "Example"); rest != "" && rest[0] >= 'a' && rest[0] <= 'z' {
			continue
		}
		var last *ast.CommentGroup
		for _, cg := range f.Comments {
			if cg.Pos() > fn.Body.Lbrace && cg.End() <= fn.Body.Rbrace {
				last = cg
			}
		}
		if last != nil && reOutput.MatchString(last.List[0].Text) {
			keep[last] = true
		}
	}
	return keep
}

// docs/implementation-rules/scripts.md#check-commentspy-and-commentcheck
func allowed(text string) bool {
	if strings.HasPrefix(text, "/*") {
		return reDirective.MatchString(text)
	}
	return text == "//" || reDirective.MatchString(text) || reLicense.MatchString(text) || rePointer.MatchString(text)
}

func prose(path string, src []byte) (*token.FileSet, []*ast.Comment, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, parser.ParseComments)
	if err != nil {
		return nil, nil, err
	}
	if generated(f) {
		return fset, nil, nil
	}
	keep := functional(path, f)
	var out []*ast.Comment
	for _, cg := range f.Comments {
		if keep[cg] {
			continue
		}
		for _, c := range cg.List {
			if !allowed(c.Text) {
				out = append(out, c)
			}
		}
	}
	return fset, out, nil
}

func exempt(p string) bool {
	for _, dir := range []string{"plugins/", "skills/agentfeedback-docs/", ".agents/", "conformance/"} {
		if strings.HasPrefix(p, dir) {
			return true
		}
	}
	return false
}

func files() ([]string, error) {
	out, err := exec.Command("git", "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", "*.go").Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files: %w", err)
	}
	var paths []string
	for _, p := range strings.Split(string(out), "\x00") {
		if p == "" || strings.Contains("/"+p, "/testdata/") || exempt(p) {
			continue
		}
		if info, err := os.Lstat(p); err != nil || !info.Mode().IsRegular() {
			continue
		}
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return paths, nil
}

func run(args []string) int {
	paths := args
	if len(paths) == 0 {
		var err error
		if paths, err = files(); err != nil {
			fmt.Fprintf(os.Stderr, "commentcheck: %v\n", err)
			return 2
		}
	}
	problems := 0
	for _, path := range paths {
		src, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commentcheck: %v\n", err)
			return 2
		}
		fset, comments, err := prose(path, src)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commentcheck: %v\n", err)
			return 2
		}
		for _, c := range comments {
			fmt.Fprintf(os.Stderr, "%s:%d: a prose comment; a program holds only tool directives and doc pointers: move the reason to the package's file under docs/implementation-rules/ and cite the section with a comment that is only its path and anchor, or delete the comment (%s)\n", path, fset.Position(c.Pos()).Line, rule)
			problems++
		}
	}
	if problems > 0 {
		fmt.Fprintf(os.Stderr, "commentcheck: %d problem(s)\n", problems)
		return 1
	}
	fmt.Printf("commentcheck: %d go files, no prose comment\n", len(paths))
	return 0
}

func main() {
	os.Exit(run(os.Args[1:]))
}
