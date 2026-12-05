package client

import (
	"bytes"
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLog(t *testing.T) {
	var hits atomic.Int64
	e := newTestEnv(t, acceptingServer(t, &hits).URL, nil)
	e.c.Submit(context.Background(), []byte(`{"kind":"friction","summary":"SECRETPAYLOAD"}`))
	e.spoolEntry(t, entryName(1), "event", "a", t0, t0)
	e.spoolEntry(t, entryName(2), "event", "b", t0, t0)
	e.c.Flush(context.Background())

	lines := logLines(t, e.cache)
	if len(lines) != 3 || lines[0]["outcome"] != OutcomeSubmitted || lines[1]["outcome"] != OutcomeFlushed || lines[2]["outcome"] != OutcomeFlushed {
		t.Fatalf("log = %v", lines)
	}
	data, _ := os.ReadFile(LogPath(e.cache))
	for _, secret := range []string{testKey, "SECRETPAYLOAD", "127.0.0.1"} {
		if bytes.Contains(data, []byte(secret)) {
			t.Errorf("log holds %q", secret)
		}
	}
	if runtime.GOOS != "windows" {
		st, _ := os.Stat(LogPath(e.cache))
		dst, _ := os.Stat(filepath.Dir(LogPath(e.cache)))
		if st.Mode().Perm() != 0o600 || dst.Mode().Perm() != 0o700 {
			t.Errorf("modes file %v dir %v", st.Mode().Perm(), dst.Mode().Perm())
		}
	}

	old := logMaxBytes
	logMaxBytes = 300
	defer func() { logMaxBytes = old }()
	for range 10 {
		e.c.Log(Valid("friction", "k"))
	}
	st, err := os.Stat(LogPath(e.cache) + ".1")
	if err != nil {
		t.Fatalf("no rotated log: %v", err)
	}
	cur, _ := os.Stat(LogPath(e.cache))
	if cur.Size() > 300 || st.Size() == 0 {
		t.Errorf("sizes current %d rotated %d", cur.Size(), st.Size())
	}
}

func TestRotateLostRace(t *testing.T) {
	old := logMaxBytes
	logMaxBytes = 10
	defer func() { logMaxBytes = old }()
	path := filepath.Join(t.TempDir(), "client.log")
	if err := os.WriteFile(path, []byte("first file, full"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := openLog(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, path+".1"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("second file, full"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err = rotateIfFull(f, path, 5)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if got, _ := os.ReadFile(path + ".1"); string(got) != "first file, full" {
		t.Errorf(".1 = %q", got)
	}
	if got, _ := os.ReadFile(path); string(got) != "second file, full" {
		t.Errorf("path = %q", got)
	}
}

func TestLogPathSingleSource(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(file), "..", "..")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "vendor", "node_modules", "testdata", ".worktrees":
				return filepath.SkipDir
			}

			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BasicLit:
				if n.Kind == token.STRING && strings.Contains(n.Value, "client.jsonl") && rel != "pkg/client/log.go" {
					t.Errorf("%s names client.jsonl; use client.LogPath", rel)
				}
			case *ast.CallExpr:
				name := ""
				switch fn := n.Fun.(type) {
				case *ast.Ident:
					name = fn.Name
				case *ast.SelectorExpr:
					name = fn.Sel.Name
				}
				if name == "LogPath" && !strings.HasPrefix(rel, "pkg/client/") && rel != "cmd/agentfeedback/doctor.go" {
					t.Errorf("%s calls LogPath", rel)
				}
			}

			return true
		})

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLogToWithoutClient(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "agentfeedback")
	var stderr bytes.Buffer
	LogTo(cache, Disabled("deny_paths"), t0, &stderr)
	lines := logLines(t, cache)
	if len(lines) != 1 || lines[0]["outcome"] != OutcomeDisabled || lines[0]["reason"] != "deny_paths" || stderr.Len() != 0 {
		t.Fatalf("log = %v, stderr %q", lines, stderr.String())
	}
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat(LogPath(cache)); st.Mode().Perm() != 0o600 {
			t.Errorf("mode %v", st.Mode().Perm())
		}
	}

	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	LogTo(blocked, Disabled("disabled"), t0, &stderr)
	if !strings.Contains(stderr.String(), "cannot write the client log") {
		t.Fatalf("stderr %q", stderr.String())
	}
	LogTo(blocked, Disabled("disabled"), t0, nil)
}

func TestLog_SessionID(t *testing.T) {
	var hits atomic.Int64
	e := newTestEnv(t, acceptingServer(t, &hits).URL, nil)
	o := e.c.Submit(context.Background(), []byte(`{"kind":"friction","summary":"s","context":{"session_id":"sess-1","cwd":"/secret/dir"}}`))
	var buf bytes.Buffer
	if err := o.Write(&buf); err != nil || strings.Contains(buf.String(), "session_id") || o.SessionID != "sess-1" {
		t.Fatalf("outcome %s %+v %v", buf.String(), o, err)
	}
	e.c.Submit(context.Background(), []byte(`{"kind":"friction","summary":"s","context":{"session_id":"`+strings.Repeat("x", 129)+`"}}`))
	e.c.Submit(context.Background(), []byte(`{"kind":"friction","summary":"s","context":{"session_id":7}}`))
	lines := logLines(t, e.cache)
	if len(lines) != 3 || lines[0]["session_id"] != "sess-1" || lines[1]["session_id"] != nil || lines[2]["session_id"] != nil {
		t.Fatalf("log = %v", lines)
	}
	data, _ := os.ReadFile(LogPath(e.cache))
	if bytes.Contains(data, []byte("/secret/dir")) {
		t.Error("the log holds other context")
	}
	if got := SessionIDOf([]byte(`{"context":{"session_id":"a"},"context2":1}`)); got != "a" {
		t.Errorf("SessionIDOf %q", got)
	}
}

func TestLog_FiledMarker(t *testing.T) {
	cache := t.TempDir()
	for _, tt := range []struct {
		o    Outcome
		want bool
	}{
		{Outcome{Outcome: OutcomeSubmitted, Kind: "friction", SessionID: "a"}, true},
		{Outcome{Outcome: OutcomeDuplicate, Kind: "friction", SessionID: "b"}, true},
		{Outcome{Outcome: OutcomeSpooled, Kind: "friction", SessionID: "c"}, true},
		{Outcome{Outcome: OutcomeFlushed, Kind: "friction", SessionID: "d"}, true},
		{Outcome{Outcome: OutcomeRejected, Kind: "friction", SessionID: "e"}, false},
		{Outcome{Outcome: OutcomeSubmitted, Kind: "event", SessionID: "f"}, false},
		{Outcome{Outcome: OutcomeSubmitted, Kind: "friction"}, false},
	} {
		LogTo(cache, tt.o, t0, nil)
		path := FiledMarkerPath(cache, tt.o.SessionID)
		info, err := os.Stat(path)
		if (err == nil) != tt.want {
			t.Errorf("%+v: marker %v", tt.o, err)
		}
		if err == nil && runtime.GOOS != "windows" && (info.Mode().Perm() != 0o600 || info.Size() != 0) {
			t.Errorf("%+v: %v", tt.o, info.Mode())
		}
	}
	if len(filepath.Base(FiledMarkerPath(cache, "a"))) != 32 || FiledMarkerPath(cache, "a") == FiledMarkerPath(cache, "b") {
		t.Error("marker name")
	}
	if info, err := os.Stat(FiledDir(cache)); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o700) {
		t.Errorf("dir %v %v", info, err)
	}
	old := time.Now().Add(-6 * 24 * time.Hour)
	if err := os.Chtimes(FiledMarkerPath(cache, "a"), old, old); err != nil {
		t.Fatal(err)
	}
	LogTo(cache, Outcome{Outcome: OutcomeSubmitted, Kind: "friction", SessionID: "a"}, t0, nil)
	if info, err := os.Stat(FiledMarkerPath(cache, "a")); err != nil || time.Since(info.ModTime()) > time.Hour {
		t.Errorf("marker not refreshed: %v %v", info, err)
	}
}
