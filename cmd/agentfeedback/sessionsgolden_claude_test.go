package main

import (
	"os"
	"path/filepath"
	"testing"
)

func init() {
	registerGoldenStore("claude-code", func(t *testing.T, home string) string {
		t.Helper()
		cwd := filepath.Join(t.TempDir(), "golden-proj")
		if err := os.Mkdir(cwd, 0o755); err != nil {
			t.Fatal(err)
		}
		copyStore(t, filepath.Join("..", "..", "internal", "sessions", "testdata", "stores", "claude-code"), os.Getenv("CLAUDE_CONFIG_DIR"),
			map[string]string{"{{SID}}": "golden-1", "{{CWD}}": cwd, "{{CWD_ENC}}": encodeCwd(cwd)})

		return cwd
	})
	registerGoldenSkillSessions("claude-code", func(t *testing.T, _, cwd string) {
		copyStore(t, filepath.Join(skillsFixtures, "claude-code"), os.Getenv("CLAUDE_CONFIG_DIR"),
			map[string]string{"{{SID}}": "golden-1", "{{CWD}}": cwd, "{{CWD_ENC}}": encodeCwd(cwd)})
	})
}
