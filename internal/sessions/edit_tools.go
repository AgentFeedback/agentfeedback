package sessions

import "slices"

var editTools = map[string][]string{
	HarnessClaudeCode: {"Edit", "MultiEdit", "Write", "NotebookEdit"},
	HarnessCodex:      {"apply_patch"},
	HarnessGeminiCLI:  {"replace", "write_file"},
	HarnessOpenCode:   {"edit", "write", "patch", "apply_patch"},
	HarnessOpenCodeV2: {"edit", "write", "patch", "apply_patch"},
}

func isEditTool(harness, tool string) bool {
	return slices.Contains(editTools[harness], tool)
}
