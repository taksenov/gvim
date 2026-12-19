//go:build darwin || linux

package tui

import (
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"gvim/internal/engine"
)

// escWait — сколько ждать продолжение escape-последовательности, прежде чем
// считать одиночный ESC выходом. Реакция человека на Esc ~100 мс, поэтому
// 25 мс незаметны, но их хватает, чтобы «ESC [ A» дошёл вторым чтением.
const escWait = 25 * time.Millisecond

// defaultMessage — строка под картой, если интерфейсу не сказали другого
// (новая сессия против продолжения старой).
const defaultMessage = "мир скрыт туманом — шагайте, чтобы открыть карту"

// Run — игровой цикл: ввод → транзакция в движке → отрисовка.
//
// Цикл событийный, а не по таймеру: кадр перерисовывается после каждой
// команды или изменения размера окна. В игре нет анимации, поэтому
// постоянный FPS только жег бы батарею.
func Run(eng *engine.Engine, journalPath, message string) error {
	term, err := Open()
	if err != nil {
		return err
	}
	defer term.Close()

	keys := readKeys(term.In())

	winch := make(chan os.Signal, 1)
	signal.Notify(winch, syscall.SIGWINCH)
	defer signal.Stop(winch)

	renderer := NewRenderer()
	if message == "" {
		message = defaultMessage
	}

	var (
		pending []byte           // хвост, который может быть началом стрелки
		escCh   <-chan time.Time // взводится, пока хвост не разобран
	)

	for {
		rows, cols := term.Size()
		frame := BuildFrame(eng, View{
			Width:       cols,
			Height:      rows,
			Message:     message,
			JournalPath: journalPath,
		})
		if err := renderer.Draw(term.Out(), frame); err != nil {
			return err
		}

		select {
		case buf, ok := <-keys:
			if !ok {
				return nil // stdin закрылся
			}
			ready, rest := splitIncompleteKeys(append(pending[:len(pending):len(pending)], buf...))
			pending = rest
			if len(pending) > 0 {
				escCh = time.After(escWait)
			} else {
				escCh = nil
			}
			quit, err := handleKeys(eng, DecodeKeys(ready), &message)
			if err != nil || quit {
				return err
			}
		case <-escCh:
			escCh = nil
			if quit, err := handleKeys(eng, DecodeKeys(pending), &message); err != nil || quit {
				return err
			}
			pending = nil
		case <-winch:
			term.RefreshSize()
			renderer.Invalidate()
		}
	}
}

// handleKeys прогоняет распознанные клавиши через движок и сообщает,
// надо ли завершать игру. message — строка состояния под картой.
func handleKeys(eng *engine.Engine, events []KeyEvent, message *string) (quit bool, err error) {
	for _, ev := range events {
		if ev.Quit {
			return true, nil
		}
		if !ev.OK {
			continue
		}
		applied, err := eng.Apply(ev.Command)
		if err != nil {
			return false, err
		}
		*message = messageFrom(applied, *message)
		if eng.State().Status == engine.StatusQuit {
			return true, nil
		}
	}
	return false, nil
}

// readKeys читает stdin в отдельной горутине и складывает куски в канал:
// основной цикл не должен блокироваться на чтении, иначе не увидит SIGWINCH.
func readKeys(in io.Reader) <-chan []byte {
	ch := make(chan []byte, 32)
	go func() {
		defer close(ch)
		buf := make([]byte, 128)
		for {
			n, err := in.Read(buf)
			if n > 0 {
				chunk := make([]byte, n)
				copy(chunk, buf[:n])
				ch <- chunk
			}
			if err != nil {
				return
			}
		}
	}()
	return ch
}

// messageFrom берёт последнее содержательное событие для строки сообщений.
func messageFrom(events []engine.Event, fallback string) string {
	for i := len(events) - 1; i >= 0; i-- {
		if text := events[i].Text(); text != "" {
			return text
		}
	}
	return fallback
}
