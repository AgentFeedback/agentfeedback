//go:build !(linux || darwin || freebsd || netbsd || openbsd || dragonfly)

package detect

import "os"

// docs/implementation-rules/internal-detect.md#locking
func tryLock(*os.File) bool { return true }
