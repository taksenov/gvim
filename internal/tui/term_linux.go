//go:build linux

package tui

import "syscall"

// В Linux настройки терминала читаются/пишутся через TCGETS/TCSETS
// (на Darwin — TIOCGETA/TIOCSETA, см. term_darwin.go).
const (
	ioctlGetTermios uintptr = syscall.TCGETS
	ioctlSetTermios uintptr = syscall.TCSETS
)
