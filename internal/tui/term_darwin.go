//go:build darwin

package tui

import "syscall"

// На Darwin настройки терминала читаются/пишутся через TIOCGETA/TIOCSETA
// (в Linux те же по смыслу запросы называются TCGETS/TCSETS — см.
// term_linux.go). Это и есть та самая «POSIX-специфика», ради которой
// терминальная часть вынесена в отдельный слой.
const (
	ioctlGetTermios uintptr = syscall.TIOCGETA
	ioctlSetTermios uintptr = syscall.TIOCSETA
)
