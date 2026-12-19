//go:build darwin || linux

package tui

import "gvim/internal/engine"

// KeyEvent — результат разбора байтов, пришедших со stdin.
type KeyEvent struct {
	Command engine.Command
	OK      bool // команду удалось распознать
	Quit    bool // Esc или Ctrl-C
}

// DecodeKeys переводит «сырые» байты TTY в команды движка.
//
// В raw mode приходит именно поток байтов: обычная клавиша — один байт,
// стрелка — ESC-последовательность из трёх байтов. Поэтому одиночный ESC
// (выход) и стрелки приходится различать по длине последовательности.
func DecodeKeys(buf []byte) []KeyEvent {
	events := make([]KeyEvent, 0, len(buf))
	for i := 0; i < len(buf); i++ {
		switch b := buf[i]; {
		case b == 0x03: // Ctrl-C
			events = append(events, KeyEvent{Quit: true})

		case b == 0x1b: // ESC или начало escape-последовательности
			if i+2 < len(buf) && buf[i+1] == '[' {
				if cmd, ok := arrowCommand(buf[i+2]); ok {
					events = append(events, KeyEvent{Command: cmd, OK: true})
				}
				i += 2
				continue
			}
			events = append(events, KeyEvent{Quit: true})

		default:
			if b >= 0x80 {
				continue // многобайтовые UTF-8 символы игрой не используются
			}
			r := rune(b)
			if dir, ok := engine.DirectionForKey(r); ok {
				events = append(events, KeyEvent{Command: engine.Move(dir), OK: true})
				continue
			}
			switch r {
			case 'r', 'R':
				events = append(events, KeyEvent{Command: engine.RestCommand(), OK: true})
			}
		}
	}
	return events
}

// splitIncompleteKeys отделяет хвост, который может быть началом
// escape-последовательности: терминал вправе прислать «ESC [ A» не одним
// чтением, и тогда одиночный ESC нельзя принимать за выход.
//
// Возвращает готовую к разбору часть куска и хвост, который надо
// подождать (до таймаута — см. Run).
func splitIncompleteKeys(buf []byte) (ready, pending []byte) {
	if n := len(buf); n >= 2 && buf[n-2] == 0x1b && buf[n-1] == '[' {
		return buf[:n-2], buf[n-2:]
	}
	if n := len(buf); n >= 1 && buf[n-1] == 0x1b {
		return buf[:n-1], buf[n-1:]
	}
	return buf, nil
}

// arrowCommand поддерживает стрелки как альтернативу hjkl-подобной раскладке.
func arrowCommand(code byte) (engine.Command, bool) {
	switch code {
	case 'A':
		return engine.Move(engine.DirUp), true
	case 'B':
		return engine.Move(engine.DirDown), true
	case 'C':
		return engine.Move(engine.DirRight), true
	case 'D':
		return engine.Move(engine.DirLeft), true
	}
	return engine.Command{}, false
}
