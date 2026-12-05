//go:build unix

package main

import "syscall"

// docs/implementation-rules/cmd-agentfeedback.md#file-inbox
const inboxOpenFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK
