package main

import (
	"path/filepath"
	"testing"
)

// docs/implementation-rules/cmd-agentfeedback.md#test-fixtures
func init() {
	registerGoldenStore("codex", func(t *testing.T, home string) string {
		t.Helper()
		cwd := "/nonexistent-af/golden-proj"
		copyStore(t, filepath.Join("..", "..", "internal", "sessions", "testdata", "stores", "codex"), filepath.Join(home, ".codex"),
			map[string]string{"{{SID}}": "0199c3a1-0000-7000-8000-00000000000", "{{CWD}}": cwd})

		return cwd
	})
	registerGoldenSkillSessions("codex", func(t *testing.T, home, cwd string) {
		copyStore(t, filepath.Join(skillsFixtures, "codex"), filepath.Join(home, ".codex"),
			map[string]string{"{{SID}}": "0199c3a1-0000-7000-8000-00000000000", "{{CWD}}": cwd})
	})
}
