package journal

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gvim/internal/engine"
)

// writeSession создаёт журнал с явной шапкой и нужным числом транзакций.
func writeSession(t *testing.T, path string, seed int64, created time.Time, moves int) *Writer {
	t.Helper()
	eng, err := engine.New(engine.Config{Rules: engine.DefaultRules, Seed: seed})
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	w, err := Create(path, Header{
		App:       "gvim-test",
		Seed:      seed,
		Rules:     engine.DefaultRules,
		RulesHash: engine.DefaultRules.Hash(),
		Start:     eng.State().Player,
		StartHash: eng.StartHash(),
		CreatedAt: created,
	})
	if err != nil {
		t.Fatalf("journal.Create: %v", err)
	}
	eng.AttachSink(w)
	for i := 0; i < moves; i++ {
		if _, err := eng.Apply(engine.Move(engine.DirRight)); err != nil {
			t.Fatalf("Apply: %v", err)
		}
	}
	return w
}

// TestResumeRestoresExactState — возврат в сессию обязан дать ровно то
// состояние, в котором игра была закрыта, и продолжить цепочку в том же файле.
func TestResumeRestoresExactState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.jsonl")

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

	commands := []engine.Command{
		engine.Move(engine.DirRight),
		engine.Move(engine.DirRight),
		engine.RestCommand(),
		engine.Move(engine.DirDown),
	}
	for _, cmd := range commands {
		if _, err := eng.Apply(cmd); err != nil {
			t.Fatalf("Apply(%s): %v", cmd, err)
		}
	}
	before := eng.State().Hash()
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	res, err := Resume(path)
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	defer res.Close()

	if got := res.State.Hash(); got != before {
		t.Fatalf("состояние не восстановилось: %s != %s", engine.ShortHash(got), engine.ShortHash(before))
	}
	if len(res.Transactions) != len(commands) {
		t.Fatalf("воспроизведено %d транзакций, ожидалось %d", len(res.Transactions), len(commands))
	}
	if res.Writer.Count() != len(commands) {
		t.Fatalf("счётчик журнала %d, ожидалось %d", res.Writer.Count(), len(commands))
	}
	if got := res.Engine.Sequence(); got != uint64(len(commands)) {
		t.Fatalf("seq движка %d, ожидалось %d", got, len(commands))
	}
	if got := res.Engine.PrevHash(); got != before {
		t.Fatal("prev_hash движка не равен хешу последней транзакции")
	}
	if res.Writer.Repaired() != 0 {
		t.Fatalf("целый журнал не должен «чиниться», отрезано %d байт", res.Writer.Repaired())
	}

	// Продолжение сессии пишется в тот же файл и продолжает seq.
	if _, err := res.Engine.Apply(engine.Move(engine.DirLeft)); err != nil {
		t.Fatalf("Apply после resume: %v", err)
	}
	if res.Writer.Count() != len(commands)+1 {
		t.Fatalf("после продолжения в журнале %d транзакций", res.Writer.Count())
	}
	if err := res.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	rec, err := Read(path)
	if err != nil {
		t.Fatalf("Read после продолжения: %v", err)
	}
	if len(rec.Transactions) != len(commands)+1 {
		t.Fatalf("в файле %d транзакций, ожидалось %d", len(rec.Transactions), len(commands)+1)
	}
	last := rec.Transactions[len(rec.Transactions)-1]
	if last.Seq != uint64(len(commands)+1) {
		t.Fatalf("seq продолжения %d, ожидалось %d", last.Seq, len(commands)+1)
	}
	if last.PrevHash != before {
		t.Fatal("цепочка хешей порвалась на первой транзакции продолжения")
	}
	if _, err := Verify(path); err != nil {
		t.Fatalf("Verify после продолжения: %v", err)
	}
}

// TestResumeEmptySession — журнал только с шапкой тоже можно продолжить.
func TestResumeEmptySession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.jsonl")
	w := writeSession(t, path, 7, time.Now(), 0)
	startHash := w.Header().StartHash
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	res, err := Resume(path)
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	defer res.Close()
	if res.State.Hash() != startHash {
		t.Fatal("сессия без команд должна восстанавливаться в стартовое состояние")
	}
	if _, err := res.Engine.Apply(engine.RestCommand()); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if err := res.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := Verify(path); err != nil {
		t.Fatalf("Verify: %v", err)
	}
}

// TestResumeRepairsTornTail — после kill -9 в файле остаётся недописанная
// последняя строка; возврат в сессию должен отрезать её и продолжить работу.
func TestResumeRepairsTornTail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "torn.jsonl")
	w := writeSession(t, path, 42, time.Now(), 2)
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatalf("OpenFile: %v", err)
	}
	if _, err := f.WriteString(`{"seq":3,"turn":2,"kind":"mo`); err != nil {
		t.Fatalf("WriteString: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	res, err := Resume(path)
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	defer res.Close()
	if res.Writer.Repaired() == 0 {
		t.Fatal("оборванный хвост должен быть отрезан")
	}
	if len(res.Transactions) != 2 {
		t.Fatalf("уцелело %d транзакций, ожидалось 2", len(res.Transactions))
	}
	if _, err := res.Engine.Apply(engine.Move(engine.DirRight)); err != nil {
		t.Fatalf("Apply после починки: %v", err)
	}
	if err := res.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	rec, err := Read(path)
	if err != nil {
		t.Fatalf("Read после починки: %v", err)
	}
	if len(rec.Transactions) != 3 {
		t.Fatalf("в файле %d транзакций, ожидалось 3", len(rec.Transactions))
	}
	if _, err := Verify(path); err != nil {
		t.Fatalf("Verify после починки: %v", err)
	}
}

// TestResumeRefusesAlienFile — дозаписывать в нечитаемый журнал нельзя.
func TestResumeRefusesAlienFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alien.jsonl")
	if err := os.WriteFile(path, []byte("это не журнал\n"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if _, err := Resume(path); err == nil {
		t.Fatal("Resume постороннего файла должен вернуть ошибку")
	}
}

// TestSessionsOrdersByCreation — список сессий: сначала валидные, свежие
// сверху; битый журнал не ломает ни список, ни выбор последней сессии.
func TestSessionsOrdersByCreation(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()

	older := writeSession(t, filepath.Join(dir, "gvim-1-old.jsonl"), 1, now.Add(-2*time.Hour), 1)
	if err := older.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	newer := writeSession(t, filepath.Join(dir, "gvim-2-new.jsonl"), 2, now.Add(-time.Hour), 2)
	if err := newer.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	broken := filepath.Join(dir, "gvim-3-broken.jsonl")
	if err := os.WriteFile(broken, []byte("не json\n"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("мимо"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	sessions, err := Sessions(dir)
	if err != nil {
		t.Fatalf("Sessions: %v", err)
	}
	if len(sessions) != 3 {
		t.Fatalf("в списке %d записей, ожидалось 3 (два журнала и битый)", len(sessions))
	}
	if sessions[0].Path != newer.Path() || sessions[1].Path != older.Path() {
		t.Fatalf("порядок неверный: %s, %s", sessions[0].Path, sessions[1].Path)
	}
	if sessions[0].TxCount != 2 || sessions[1].TxCount != 1 {
		t.Fatalf("счётчики транзакций неверны: %d, %d", sessions[0].TxCount, sessions[1].TxCount)
	}
	if last := sessions[len(sessions)-1]; last.Valid() {
		t.Fatal("битый журнал должен помечаться как невалидный")
	}

	latest, err := Latest(dir)
	if err != nil {
		t.Fatalf("Latest: %v", err)
	}
	if latest.Path != newer.Path() {
		t.Fatalf("последняя сессия: %s, ожидалось %s", latest.Path, newer.Path())
	}

	if _, err := Sessions(filepath.Join(dir, "нет-такого")); err == nil ||
		!strings.Contains(err.Error(), "не найден") {
		t.Fatalf("ожидалась ошибка про отсутствующий каталог, получено %v", err)
	}
}
