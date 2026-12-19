package engine

import "testing"

func TestFogOfWarIsRevealedWhileMoving(t *testing.T) {
	eng := newTestEngine(t, DefaultRules, flatWorld{TerrainMeadow})

	start := eng.State().Player
	if !eng.Explored(start) {
		t.Fatal("стартовая клетка должна быть открыта сразу")
	}
	if eng.Explored(Vec2{X: start.X + 10, Y: start.Y}) {
		t.Fatal("дальняя клетка не должна быть открыта")
	}
	initial := eng.State().ExploredCount()

	events, err := eng.Apply(Move(DirRight))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if events[0].Discovered == 0 || events[0].Discovered >= initial {
		t.Fatalf("шаг должен открыть часть новых клеток, открыто %d (всего было %d)",
			events[0].Discovered, initial)
	}
	if !eng.Explored(start.Add(Vec2{X: 1, Y: 0})) {
		t.Fatal("клетка после шага должна быть открыта")
	}
	if got := eng.State().ExploredCount(); got <= initial {
		t.Fatalf("карта должна расти: было %d, стало %d", initial, got)
	}
}

func TestMountainsBlockSight(t *testing.T) {
	world := mapWorld{cells: map[Vec2]Terrain{{X: 1, Y: 0}: TerrainMountains}, def: TerrainMeadow}
	eng := newTestEngine(t, DefaultRules, world)

	if !eng.InSight(Vec2{X: 1, Y: 0}) {
		t.Fatal("гора в зоне обзора сама должна быть видна")
	}
	if eng.InSight(Vec2{X: 2, Y: 0}) {
		t.Fatal("за горой клетка не должна быть видна")
	}
	if eng.Explored(Vec2{X: 2, Y: 0}) {
		t.Fatal("закрытая горами клетка не должна открываться")
	}
}

func TestDeterministicReplay(t *testing.T) {
	commands := []Command{
		Move(DirRight), Move(DirRight), Move(DirDown), Move(DirUpLeft),
		RestCommand(), Move(DirDownRight), Move(DirLeft), Move(DirUp),
	}

	run := func() (*Engine, *memSink) {
		sink := &memSink{}
		eng, err := New(Config{Rules: DefaultRules, Seed: 777, Sink: sink})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		for _, cmd := range commands {
			if _, err := eng.Apply(cmd); err != nil {
				t.Fatalf("Apply(%s): %v", cmd, err)
			}
		}
		return eng, sink
	}

	first, firstSink := run()
	second, secondSink := run()

	if first.State().Hash() != second.State().Hash() {
		t.Fatal("одинаковые сессии должны давать одинаковый хеш состояния")
	}
	if first.StartHash() != second.StartHash() {
		t.Fatal("стартовые хеши должны совпадать")
	}
	if len(firstSink.txs) != len(secondSink.txs) || len(firstSink.txs) != len(commands) {
		t.Fatalf("ожидалось %d транзакций, получено %d и %d",
			len(commands), len(firstSink.txs), len(secondSink.txs))
	}
}

func TestTransactionChain(t *testing.T) {
	sink := &memSink{}
	eng := newTestEngine(t, DefaultRules, flatWorld{TerrainMeadow})
	eng.AttachSink(sink)

	commands := []Command{Move(DirRight), Move(DirUp), RestCommand(), Move(DirDownRight)}
	for _, cmd := range commands {
		if _, err := eng.Apply(cmd); err != nil {
			t.Fatalf("Apply(%s): %v", cmd, err)
		}
	}

	prev := eng.StartHash()
	for i, tx := range sink.txs {
		if tx.Seq != uint64(i+1) {
			t.Fatalf("транзакция %d: seq=%d", i+1, tx.Seq)
		}
		if tx.PrevHash != prev {
			t.Fatalf("транзакция %d: цепочка хешей разорвана", i+1)
		}
		prev = tx.StateHash
	}
	if prev != eng.State().Hash() {
		t.Fatal("последний StateHash должен совпадать с хешем состояния")
	}
}

func TestInvalidCommandIsAnError(t *testing.T) {
	eng := newTestEngine(t, DefaultRules, flatWorld{TerrainMeadow})
	if _, err := eng.Apply(Command{Kind: "teleport"}); err == nil {
		t.Fatal("неизвестная команда должна давать ошибку, а не транзакцию")
	}
	if _, err := eng.Apply(Move(DirNone)); err == nil {
		t.Fatal("move без направления должен давать ошибку")
	}
}
