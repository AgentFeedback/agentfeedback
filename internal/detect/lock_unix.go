//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package detect

import (
	"errors"
	"os"
	"syscall"
)

// docs/implementation-rules/internal-detect.md#locking
func tryLock(f *os.File) bool {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)

	return !errors.Is(err, syscall.EWOULDBLOCK)
}
