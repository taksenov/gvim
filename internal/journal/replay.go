package journal

import (
	"fmt"

	"gvim/internal/engine"
)

// Result — итог воспроизведения журнала.
type Result struct {
	Path         string
	Header       Header
	Transactions []engine.Transaction
	State        *engine.GameState
	// Engine — движок, восстановленный в конечном состоянии сессии.
	// Replay его отдаёт, чтобы continue-сессии (journal.Resume) не пришлось
	// проигрывать журнал второй раз.
	Engine  *engine.Engine
	Commits int
	Rejects int
}

// Replay восстанавливает сессию из журнала транзакций.
//
// Алгоритм — тот же, что и в живой игре: создать движок с теми же
// правилами/сидом/стартовой клеткой, затем проиграть команды одну за
// другой через engine.Apply. После каждой транзакции сравнивается хеш
// состояния: любое расхождение — это испорченный или несовместимый
// журнал, и об этом сообщается с номером записи.
func Replay(path string) (*Result, error) {
	rec, err := Read(path)
	if err != nil {
		return nil, err
	}

	hdr := rec.Header
	if err := hdr.Rules.Validate(); err != nil {
		return nil, fmt.Errorf("%s: правила в журнале: %w", path, err)
	}
	if got := hdr.Rules.Hash(); got != hdr.RulesHash {
		return nil, fmt.Errorf("%s: хеш правил не совпадает с записанным (журнал %s, расчёт %s)",
			path, engine.ShortHash(hdr.RulesHash), engine.ShortHash(got))
	}

	eng, err := engine.New(engine.Config{
		Rules: hdr.Rules,
		Seed:  hdr.Seed,
		Start: hdr.Start,
	})
	if err != nil {
		return nil, fmt.Errorf("%s: движок: %w", path, err)
	}
	if eng.StartHash() != hdr.StartHash {
		return nil, fmt.Errorf("%s: стартовое состояние не воспроизводится (журнал %s, replay %s)",
			path, engine.ShortHash(hdr.StartHash), engine.ShortHash(eng.StartHash()))
	}

	res := &Result{
		Path:         path,
		Header:       hdr,
		Transactions: rec.Transactions,
	}

	for i, tx := range rec.Transactions {
		cmd, err := tx.Command()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if _, err := eng.Apply(cmd); err != nil {
			return nil, fmt.Errorf("%s: транзакция #%d: %w", path, i+1, err)
		}
		if got := eng.State().Hash(); got != tx.StateHash {
			return nil, fmt.Errorf("%s: транзакция #%d: состояние не воспроизводится (журнал %s, replay %s)",
				path, i+1, engine.ShortHash(tx.StateHash), engine.ShortHash(got))
		}
		switch tx.Result {
		case engine.ResultCommit:
			res.Commits++
		case engine.ResultReject:
			res.Rejects++
		}
	}

	res.State = eng.State()
	res.Engine = eng
	return res, nil
}

// Verify воспроизводит журнал и проверяет дополнительно, что итоговый
// хеш совпадает с последней записью журнала. Отдельная функция нужна,
// чтобы CLI мог показывать «проверка пройдена» без разбора полей.
func Verify(path string) (*Result, error) {
	res, err := Replay(path)
	if err != nil {
		return nil, err
	}
	expected := res.Header.StartHash
	if n := len(res.Transactions); n > 0 {
		expected = res.Transactions[n-1].StateHash
	}
	if got := res.State.Hash(); got != expected {
		return nil, fmt.Errorf("%s: итоговый хеш не совпадает (журнал %s, replay %s)",
			path, engine.ShortHash(expected), engine.ShortHash(got))
	}
	return res, nil
}
