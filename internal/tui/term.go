//go:build darwin || linux

package tui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
)

// ANSI-последовательности управления экраном.
//
//	?1049h — переключиться на «альтернативный экран» (как vim/less):
//	         после выхода содержимое терминала остаётся прежним;
//	?25l   — спрятать курсор (он прыгает по экрану при отрисовке);
//	2J     — очистить экран.
const (
	enterScreen = "\x1b[?1049h\x1b[2J\x1b[?25l"
	leaveScreen = "\x1b[0m\x1b[?25h\x1b[?1049l"
)

// Terminal — обёртка над TTY: raw mode, размер, восстановление настроек.
type Terminal struct {
	in   *os.File
	out  *os.File
	fd   int
	orig syscall.Termios
	raw  bool
	rows int
	cols int
}

// Open переводит терминал в raw mode и включает альтернативный экран.
// Требует реального TTY: под pipe/в отладочной консоли IDE работать не будет.
func Open() (*Terminal, error) {
	in, out := os.Stdin, os.Stdout
	fd := int(in.Fd())

	if !isTerminal(fd) || !isTerminal(int(out.Fd())) {
		return nil, errors.New("нужен настоящий терминал: запустите игру в TTY, а не через pipe или консоль IDE")
	}

	orig, err := getTermios(fd)
	if err != nil {
		return nil, fmt.Errorf("termios: %w", err)
	}

	t := &Terminal{in: in, out: out, fd: fd, orig: orig}
	if err := setTermios(fd, makeRaw(orig)); err != nil {
		return nil, fmt.Errorf("перевод в raw mode: %w", err)
	}
	t.raw = true

	if _, err := io.WriteString(out, enterScreen); err != nil {
		t.Close()
		return nil, err
	}

	t.refreshSize()
	return t, nil
}

// Close возвращает терминал в исходное состояние. Вызывать обязательно
// (через defer): иначе оболочка останется без эха и канонического ввода.
func (t *Terminal) Close() {
	if t == nil {
		return
	}
	if t.out != nil {
		_, _ = io.WriteString(t.out, leaveScreen)
	}
	if t.raw {
		_ = setTermios(t.fd, t.orig)
		t.raw = false
	}
}

// RefreshSize перечитывает размер терминала (после SIGWINCH).
func (t *Terminal) RefreshSize() { t.refreshSize() }

func (t *Terminal) refreshSize() {
	rows, cols, err := termSize(t.fd)
	if err != nil || rows <= 0 || cols <= 0 {
		rows, cols = 24, 80
	}
	t.rows, t.cols = rows, cols
}

// Size — текущий размер терминала в символах.
func (t *Terminal) Size() (rows, cols int) { return t.rows, t.cols }

// In — входной поток (stdin).
func (t *Terminal) In() *os.File { return t.in }

// Out — выходной поток (stdout).
func (t *Terminal) Out() *os.File { return t.out }
