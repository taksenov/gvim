package tui

import (
	"bytes"
	"strings"
	"testing"

	"gvim/internal/engine"
)

// flatMeadow — тестовый мир: везде луг, чтобы отрисовка была предсказуемой.
type flatMeadow struct{}

func (flatMeadow) Cell(p engine.Vec2) engine.Cell {
	return engine.Cell{Pos: p, Terrain: engine.TerrainMeadow}
}

func testEngine(t *testing.T) *engine.Engine {
	t.Helper()
	eng, err := engine.New(engine.Config{
		Rules: engine.DefaultRules,
		World: flatMeadow{},
		Seed:  1,
	})
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	return eng
}

func TestFrameCentersPlayer(t *testing.T) {
	eng := testEngine(t)
	f := BuildFrame(eng, View{Width: 40, Height: 20})
	centerY := len(f.Rows) / 2
	centerX := f.Width / 2
	if got := f.Rows[centerY][centerX].Glyph; got != '@' {
		t.Fatalf("в центре кадра ожидался игрок, получен %q", got)
	}
	if !f.Rows[centerY][centerX].Bold {
		t.Fatal("игрок должен быть выделен")
	}
}

func TestFrameHidesFog(t *testing.T) {
	eng := testEngine(t)
	f := BuildFrame(eng, View{Width: 60, Height: 24})

	fog, meadow := 0, 0
	for _, row := range f.Rows {
		for _, span := range row {
			switch span.Glyph {
			case ' ':
				fog++
			case engine.TerrainMeadow.Glyph():
				meadow++
			}
		}
	}
	if fog == 0 {
		t.Fatal("туман войны должен скрывать часть карты")
	}
	if meadow == 0 || meadow > 60 {
		t.Fatalf("видимая область подозрительна: %d клеток луга", meadow)
	}
}

func TestExploredCellBecomesDim(t *testing.T) {
	eng := testEngine(t)
	start := eng.State().Player
	for i := 0; i < 4; i++ {
		if _, err := eng.Apply(engine.Move(engine.DirRight)); err != nil {
			t.Fatalf("Apply: %v", err)
		}
	}

	f := BuildFrame(eng, View{Width: 40, Height: 20})
	offsetX := eng.State().Player.X - f.Width/2
	offsetY := eng.State().Player.Y - len(f.Rows)/2

	span := f.Rows[start.Y-offsetY][start.X-offsetX]
	if span.Glyph != engine.TerrainMeadow.Glyph() {
		t.Fatalf("открытая клетка должна показывать поверхность, получено %q", span.Glyph)
	}
	if span.Bold {
		t.Fatal("клетка вне обзора не должна подсвечиваться")
	}
	if span.Color != engine.TerrainMeadow.DimColor() {
		t.Fatalf("ожидался тусклый цвет %d, получен %d", engine.TerrainMeadow.DimColor(), span.Color)
	}
}

func TestFrameContainsStatusAndMessage(t *testing.T) {
	eng := testEngine(t)
	f := BuildFrame(eng, View{Width: 60, Height: 24, Message: "проверка", JournalPath: "sessions/x.jsonl"})

	if !strings.Contains(f.Status, "шаги") {
		t.Fatalf("в статусе нет шагов: %q", f.Status)
	}
	if f.Message != "проверка" {
		t.Fatalf("сообщение потерялось: %q", f.Message)
	}
	if !strings.Contains(f.Hint, "sessions/x.jsonl") {
		t.Fatalf("в подсказке нет пути журнала: %q", f.Hint)
	}
}

func TestRendererDiffsFrames(t *testing.T) {
	eng := testEngine(t)
	var out bytes.Buffer

	r := NewRenderer()
	frame := BuildFrame(eng, View{Width: 40, Height: 20})

	if err := r.Draw(&out, frame); err != nil {
		t.Fatalf("Draw: %v", err)
	}
	first := out.String()
	if !strings.Contains(first, "\x1b[2J") {
		t.Fatal("первый кадр должен очищать экран")
	}
	if !strings.Contains(first, "\x1b[?") && !strings.Contains(first, "\x1b[1;38;5;") {
		t.Fatal("в кадре нет ни одной SGR-последовательности")
	}

	out.Reset()
	if err := r.Draw(&out, frame); err != nil {
		t.Fatalf("Draw: %v", err)
	}
	if strings.Contains(out.String(), "\x1b[2J") {
		t.Fatal("повторный одинаковый кадр не должен очищать экран целиком")
	}

	out.Reset()
	r.Invalidate()
	if err := r.Draw(&out, frame); err != nil {
		t.Fatalf("Draw: %v", err)
	}
	if !strings.Contains(out.String(), "\x1b[2J") {
		t.Fatal("после Invalidate ожидалась полная перерисовка")
	}
}

func TestDecodeKeys(t *testing.T) {
	events := DecodeKeys([]byte("qweasdzxr\x1b"))
	if len(events) != 10 {
		t.Fatalf("ожидалось 10 событий (8 шагов, отдых, выход), получено %d: %+v", len(events), events)
	}
	last := events[len(events)-1]
	if !last.Quit {
		t.Fatal("последним событием должен быть выход по Esc")
	}

	moves := 0
	rests := 0
	for _, ev := range events[:9] {
		if !ev.OK {
			t.Fatalf("команда не распознана: %+v", ev)
		}
		if ev.Command.Kind == engine.CmdMove {
			moves++
		} else if ev.Command.Kind == engine.CmdRest {
			rests++
		}
	}
	if moves != 8 || rests != 1 {
		t.Fatalf("ожидалось 8 шагов и 1 отдых, получено %d и %d", moves, rests)
	}

	if evs := DecodeKeys([]byte{0x03}); len(evs) != 1 || !evs[0].Quit {
		t.Fatal("Ctrl-C должен означать выход")
	}

	arrows := DecodeKeys([]byte("\x1b[A\x1b[D"))
	if len(arrows) != 2 || arrows[0].Command.Dir != engine.DirUp || arrows[1].Command.Dir != engine.DirLeft {
		t.Fatalf("стрелки разобраны неверно: %+v", arrows)
	}
}

// TestSplitIncompleteKeys проверяет буферизацию хвоста: стрелка, пришедшая
// двумя чтениями, не должна превращаться в выход по одиночному ESC.
func TestSplitIncompleteKeys(t *testing.T) {
	cases := []struct {
		name    string
		buf     string
		ready   string
		pending string
	}{
		{"просто клавиша", "d", "d", ""},
		{"одиночный ESC", "\x1b", "", "\x1b"},
		{"ESC в конце пачки", "dd\x1b", "dd", "\x1b"},
		{"ESC [ в конце пачки", "dd\x1b[", "dd", "\x1b["},
		{"целая стрелка", "d\x1b[A", "d\x1b[A", ""},
	}
	for _, c := range cases {
		ready, pending := splitIncompleteKeys([]byte(c.buf))
		if string(ready) != c.ready || string(pending) != c.pending {
			t.Fatalf("%s: получено ready=%q pending=%q, ожидалось %q и %q",
				c.name, ready, pending, c.ready, c.pending)
		}
	}

	// Склейка двух чтений воспроизводит стрелку, которую нельзя принять за выход.
	ready, pending := splitIncompleteKeys([]byte("d\x1b["))
	if string(pending) != "\x1b[" {
		t.Fatalf("ожидался отложенный хвост ESC [, получено %q", pending)
	}
	joined := append(append([]byte(nil), pending...), 'A')
	evs := DecodeKeys(append([]byte(ready), joined...))
	if len(evs) != 2 || evs[0].Command.Dir != engine.DirRight || evs[1].Command.Dir != engine.DirUp {
		t.Fatalf("после склейки ожидались шаг вправо и шаг вверх, получено %+v", evs)
	}
	for _, ev := range evs {
		if ev.Quit {
			t.Fatal("склеенная стрелка не должна означать выход")
		}
	}
}
