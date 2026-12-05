//go:build !(linux || darwin || freebsd || netbsd || openbsd || dragonfly)

package harness

import "io"

// docs/implementation-rules/internal-harness.md#lock
func Lock(Env, io.Writer, string) (func(), error) { return func() {}, nil }
