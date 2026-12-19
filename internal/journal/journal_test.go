package journal

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gvim/internal/engine"
)

// newSession создаёт живой движок с журналом во временном каталоге.
func newSession(t *testing.T) (*engine.Engine, *Writer) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "journal.jsonl")

	eng, err := engine.New(engine.Config{Rules: engine.DefaultRules, Seed: 99})
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}

	w, err := Create(path, Header{
		App:       "gvim-test",
		Seed:      99,
		Rules:     engine.DefaultRules,
		RulesHash: engine.DefaultRules.Hash(),
		Start:     eng.State().Player,
		StartHash: eng.StartHash(),
	})
	if err != nil {
		t.Fatalf("journal.Create: %v", err)
	}
	eng.AttachSink(w)
	return eng, w
}

func TestJournalRoundTripAndReplay(t *testing.T) {
	eng, w := newSession(t)
	commands := []engine.Command{
		engine.Move(engine.DirRight),
		engine.Move(engine.DirDown),
		engine.RestCommand(),
		engine.Move(engine.DirUpLeft),
	}
	for _, cmd := range commands {
		if _, err := eng.Apply(cmd); err != nil {
			t.Fatalf("Apply(%s): %v", cmd, err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if w.Count() != len(commands) {
		t.Fatalf("в журнале %d транзакций, ожидалось %d", w.Count(), len(commands))
	}

	res, err := Verify(w.Path())
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if res.State.Hash() != eng.State().Hash() {
		t.Fatalf("replay воспроизвёл другое состояние: %s != %s",
			engine.ShortHash(res.State.Hash()), engine.ShortHash(eng.State().Hash()))
	}
	if res.State.Player != eng.State().Player {
		t.Fatalf("позиция игрока не совпала: %s != %s", res.State.Player, eng.State().Player)
	}
	if len(res.Transactions) != len(commands) {
		t.Fatalf("в результате %d транзакций, ожидалось %d", len(res.Transactions), len(commands))
	}
}

func TestJournalKeepsRejectedTransactions(t *testing.T) {
	eng, w := newSession(t)
	// Разворачиваемся и уходим в море/горы — рано или поздно получим отказ,
	// а отказ тоже обязан попасть в журнал.
	for i := 0; i < 40; i++ {
		if _, err := eng.Apply(engine.Move(engine.DirLeft)); err != nil {
			t.Fatalf("Apply: %v", err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	res, err := Replay(w.Path())
	if err != nil {
		t.Fatalf("Replay: %v", err)
	}
	if res.Commits+res.Rejects != 40 {
		t.Fatalf("commit+reject = %d, ожидалось 40", res.Commits+res.Rejects)
	}
	if res.State.Hash() != eng.State().Hash() {
		t.Fatal("отклонённые транзакции сломали воспроизведение")
	}
}

// rewriteLines читает журнал построчно, даёт править выбранную строку
// и записывает файл назад.
func rewriteLines(t *testing.T, path string, edit func(index int, line string) string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	for i := range lines {
		lines[i] = edit(i, lines[i])
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

func TestJournalDetectsBrokenHash(t *testing.T) {
	eng, w := newSession(t)
	for i := 0; i < 3; i++ {
		if _, err := eng.Apply(engine.Move(engine.DirRight)); err != nil {
			t.Fatalf("Apply: %v", err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	rewriteLines(t, w.Path(), func(index int, line string) string {
		if index != 2 {
			return line
		}
		var tx map[string]any
		if err := json.Unmarshal([]byte(line), &tx); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		tx["state_hash"] = strings.Repeat("0", 64)
		raw, err := json.Marshal(tx)
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		return string(raw)
	})

	if _, err := Verify(w.Path()); err == nil {
		t.Fatal("испорченный хеш должен обнаруживаться")
	}
}

func TestJournalDetectsRulesMismatch(t *testing.T) {
	eng, w := newSession(t)
	if _, err := eng.Apply(engine.Move(engine.DirRight)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	rewriteLines(t, w.Path(), func(index int, line string) string {
		if index != 0 {
			return line
		}
		var hdr map[string]any
		if err := json.Unmarshal([]byte(line), &hdr); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		rules := hdr["rules"].(map[string]any)
		rules["max_steps"] = float64(7)
		raw, err := json.Marshal(hdr)
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		return string(raw)
	})

	_, err := Replay(w.Path())
	if err == nil || !strings.Contains(err.Error(), "правил") {
		t.Fatalf("ожидалась ошибка про правила, получено %v", err)
	}
}

func TestJournalDetectsTruncatedFile(t *testing.T) {
	eng, w := newSession(t)
	for i := 0; i < 2; i++ {
		if _, err := eng.Apply(engine.Move(engine.DirRight)); err != nil {
			t.Fatalf("Apply: %v", err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	data, err := os.ReadFile(w.Path())
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if len(data) < 30 {
		t.Fatalf("журнал подозрительно короткий: %d байт", len(data))
	}
	// Обрезаем последнюю транзакцию «на середине» — как при kill -9.
	if err := os.WriteFile(w.Path(), data[:len(data)-25], 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if _, err := Read(w.Path()); err == nil {
		t.Fatal("оборванная запись должна обнаруживаться")
	}
}
