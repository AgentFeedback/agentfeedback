//go:build unix

package sessions

import (
	"os"
	"syscall"
)

// docs/implementation-rules/internal-sessions.md#cursor-transcripts
func openCursorFile(root *os.Root, path string) (*os.File, error) {
	return root.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
