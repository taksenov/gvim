//go:build darwin || linux

package tui

import (
	"syscall"
	"unsafe"
)

// winsize — структура ответа на TIOCGWINSZ (см. termios(4)).
type winsize struct {
	rows   uint16
	cols   uint16
	xpixel uint16
	ypixel uint16
}

// ioctlPtr — тонкая обёртка над системным вызовом ioctl.
// unsafe.Pointer здесь неизбежен: ядро ждёт указатель на C-структуру.
func ioctlPtr(fd int, req uintptr, arg unsafe.Pointer) error {
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req, uintptr(arg)); errno != 0 {
		return errno
	}
	return nil
}

// getTermios читает текущие настройки терминала.
func getTermios(fd int) (syscall.Termios, error) {
	var t syscall.Termios
	err := ioctlPtr(fd, ioctlGetTermios, unsafe.Pointer(&t))
	return t, err
}

// setTermios применяет настройки терминала.
func setTermios(fd int, t syscall.Termios) error {
	local := t
	return ioctlPtr(fd, ioctlSetTermios, unsafe.Pointer(&local))
}

// makeRaw — аналог cfmakeraw(3): выключаем эхо, канонический режим,
// обработку сигналов по Ctrl-C и переводим терминал в посимвольное чтение.
//
// Именно поэтому после запуска игры терминал — это «сырой» поток байтов,
// а не построчный ввод с эхом. И именно поэтому восстановление
// исходных настроек в Close критично для жизни терминала.
func makeRaw(t syscall.Termios) syscall.Termios {
	t.Iflag &^= syscall.IGNBRK | syscall.BRKINT | syscall.PARMRK | syscall.ISTRIP |
		syscall.INLCR | syscall.IGNCR | syscall.ICRNL | syscall.IXON
	t.Oflag &^= syscall.OPOST
	t.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
	t.Cflag &^= syscall.CSIZE | syscall.PARENB
	t.Cflag |= syscall.CS8
	t.Cc[syscall.VMIN] = 1  // отдавать байт сразу, не ждать строки
	t.Cc[syscall.VTIME] = 0 // без таймаута
	return t
}

// isTerminal сообщает, является ли дескриптор терминалом.
func isTerminal(fd int) bool {
	_, err := getTermios(fd)
	return err == nil
}

// termSize спрашивает у терминала размер в символах.
func termSize(fd int) (rows, cols int, err error) {
	var ws winsize
	if err := ioctlPtr(fd, syscall.TIOCGWINSZ, unsafe.Pointer(&ws)); err != nil {
		return 0, 0, err
	}
	return int(ws.rows), int(ws.cols), nil
}
