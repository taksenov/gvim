package journal

import (
	"fmt"
)

// Resumed — сессия, открытая на продолжение: восстановленный движок и
// журнал в режиме дозаписи.
type Resumed struct {
	*Result
	Writer *Writer
}

// Resume возвращает игру ровно в то состояние, в котором сессия закончилась.
//
// Это не «новая игра с тем же сидом»: движок создаётся из шапки журнала,
// проигрывает все транзакции и получает sink, который дописывает новые
// записи в тот же файл. Поэтому seq и цепочка prev_hash продолжаются,
// а verify по-прежнему проходит по всей истории сессии.
//
// Вызывающий обязан закрыть сессию через Resumed.Close.
func Resume(path string) (*Resumed, error) {
	w, err := Open(path)
	if err != nil {
		return nil, err
	}
	res, err := Replay(path)
	if err != nil {
		_ = w.Close()
		return nil, err
	}
	res.Engine.AttachSink(w)
	return &Resumed{Result: res, Writer: w}, nil
}

// Close закрывает журнал сессии.
func (r *Resumed) Close() error { return r.Writer.Close() }

// ContinueMessage — строка для интерфейса: что это не новая игра, а
// продолжение, и сколько в сессии уже было команд.
func (r *Resumed) ContinueMessage() string {
	return fmt.Sprintf("продолжение сессии: транзакций уже %d, ход %d, шагов %d/%d",
		len(r.Transactions), r.State.Turn, r.State.Steps, r.Header.Rules.MaxSteps)
}
