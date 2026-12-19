package engine

import "testing"

// flatWorld — тестовый мир: везде одна и та же поверхность.
type flatWorld struct{ terrain Terrain }

func (w flatWorld) Cell(p Vec2) Cell { return Cell{Pos: p, Terrain: w.terrain} }

// mapWorld — тестовый мир с точечными «пятнами» поверхностей.
type mapWorld struct {
	cells map[Vec2]Terrain
	def   Terrain
}

func (w mapWorld) Cell(p Vec2) Cell {
	if t, ok := w.cells[p]; ok {
		return Cell{Pos: p, Terrain: t}
	}
	return Cell{Pos: p, Terrain: w.def}
}

// memSink — журнал в памяти: проверяем транзакции без файлов.
type memSink struct{ txs []Transaction }

func (s *memSink) AppendTx(tx Transaction) error {
	s.txs = append(s.txs, tx)
	return nil
}

func newTestEngine(t *testing.T, rules Rules, world WorldMap) *Engine {
	t.Helper()
	eng, err := New(Config{Rules: rules, World: world, Seed: 42})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return eng
}

func TestMoveAllDirections(t *testing.T) {
	for _, dir := range AllDirections() {
		t.Run(dir.String(), func(t *testing.T) {
			eng := newTestEngine(t, DefaultRules, flatWorld{TerrainMeadow})
			before := eng.State().Player

			events, err := eng.Apply(Move(dir))
			if err != nil {
				t.Fatalf("Apply: %v", err)
			}
			if len(events) != 1 || events[0].Kind != EventMoved {
				t.Fatalf("ожидалось событие moved, получено %+v", events)
			}
			want := before.Add(dir.Delta())
			if got := eng.State().Player; got != want {
				t.Fatalf("позиция: получено %s, ожидалось %s", got, want)
			}
			if got := eng.State().Steps; got != DefaultRules.MaxSteps-DefaultRules.StepCost(dir) {
				t.Fatalf("шаги: получено %d", got)
			}
		})
	}
}

func TestStepLimitAndRest(t *testing.T) {
	rules := DefaultRules
	rules.MaxSteps = 2
	rules.RestRestore = 1

	eng := newTestEngine(t, rules, flatWorld{TerrainMeadow})
	eng.AttachSink(&memSink{})

	for i := 0; i < 2; i++ {
		if _, err := eng.Apply(Move(DirRight)); err != nil {
			t.Fatalf("шаг %d: %v", i+1, err)
		}
	}
	if got := eng.State().Steps; got != 0 {
		t.Fatalf("шаги должны быть исчерпаны, получено %d", got)
	}

	before := eng.State().Clone()
	events, err := eng.Apply(Move(DirRight))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(events) != 1 || events[0].Kind != EventRejected {
		t.Fatalf("ожидался отказ, получено %+v", events)
	}
	if eng.State().Hash() != before.Hash() {
		t.Fatal("отклонённая команда не должна менять состояние")
	}

	events, err = eng.Apply(RestCommand())
	if err != nil {
		t.Fatalf("Rest: %v", err)
	}
	if len(events) != 1 || events[0].Kind != EventRested {
		t.Fatalf("ожидался отдых, получено %+v", events)
	}
	if got := eng.State().Steps; got != 1 {
		t.Fatalf("после отдыха ожидался 1 шаг, получено %d", got)
	}

	// Отдых не должен поднимать шаги выше лимита.
	if _, err := eng.Apply(RestCommand()); err != nil {
		t.Fatalf("Rest: %v", err)
	}
	events, _ = eng.Apply(RestCommand())
	if events[0].Kind != EventRejected {
		t.Fatalf("отдых сверх лимита должен отклоняться, получено %+v", events)
	}
	if got := eng.State().Steps; got != rules.MaxSteps {
		t.Fatalf("шаги не должны превышать лимит, получено %d", got)
	}
}

func TestRestWithoutCap(t *testing.T) {
	rules := DefaultRules
	rules.RestCaps = false
	rules.MaxSteps = 5
	rules.RestRestore = 3

	eng := newTestEngine(t, rules, flatWorld{TerrainMeadow})
	if _, err := eng.Apply(RestCommand()); err != nil {
		t.Fatalf("Rest: %v", err)
	}
	if got := eng.State().Steps; got != 8 {
		t.Fatalf("без caps отдых должен превышать лимит, получено %d", got)
	}
}

func TestDiagonalCost(t *testing.T) {
	rules := DefaultRules
	rules.MaxSteps = 1
	rules.DiagonalCost = 2
	rules.OrthogonalCost = 1

	eng := newTestEngine(t, rules, flatWorld{TerrainMeadow})
	events, _ := eng.Apply(Move(DirDownRight))
	if events[0].Kind != EventRejected {
		t.Fatalf("диагональ за 2 шага при 1 доступном должна отклоняться, получено %+v", events)
	}
	events, _ = eng.Apply(Move(DirRight))
	if events[0].Kind != EventMoved {
		t.Fatalf("обычный шаг за 1 должен проходить, получено %+v", events)
	}
}

func TestImpassableTerrain(t *testing.T) {
	world := mapWorld{cells: map[Vec2]Terrain{{X: 0, Y: -1}: TerrainMountains}, def: TerrainMeadow}
	eng := newTestEngine(t, DefaultRules, world)
	before := eng.State().Clone()

	events, _ := eng.Apply(Move(DirUp))
	if events[0].Kind != EventRejected {
		t.Fatalf("в горы ходить нельзя, получено %+v", events)
	}
	if eng.State().Hash() != before.Hash() {
		t.Fatal("отказ не должен менять состояние")
	}
}

func TestQuitStopsGame(t *testing.T) {
	eng := newTestEngine(t, DefaultRules, flatWorld{TerrainMeadow})
	if _, err := eng.Apply(QuitCommand()); err != nil {
		t.Fatalf("Quit: %v", err)
	}
	if eng.State().Status != StatusQuit {
		t.Fatalf("статус: %s", eng.State().Status)
	}
	events, _ := eng.Apply(Move(DirRight))
	if events[0].Kind != EventRejected {
		t.Fatalf("после выхода команды должны отклоняться, получено %+v", events)
	}
}
