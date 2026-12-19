package gui

import (
	"testing"

	"gvim/internal/engine"
)

// newTestEngine — движок на явном сиде: тесты не должны зависеть от времени.
func newTestEngine(t *testing.T) *engine.Engine {
	t.Helper()
	eng, err := engine.New(engine.Config{Rules: engine.DefaultRules, Seed: 7})
	if err != nil {
		t.Fatalf("движок: %v", err)
	}
	return eng
}

func TestSnapshotCutsWindowAroundPlayer(t *testing.T) {
	eng := newTestEngine(t)
	snap := BuildSnapshot(eng, View{Cols: 41, Rows: 21})

	if snap.Cols != 41 || snap.Rows != 21 {
		t.Fatalf("окно %dx%d, ожидалось 41x21", snap.Cols, snap.Rows)
	}
	if len(snap.Cells) != 41*21 {
		t.Fatalf("клеток %d, ожидалось %d", len(snap.Cells), 41*21)
	}

	st := eng.State()
	want := engine.Vec2{X: st.Player.X - 20, Y: st.Player.Y - 10}
	if snap.Offset != want {
		t.Fatalf("смещение окна %s, ожидалось %s", snap.Offset, want)
	}
	// Игрок должен попасть ровно в центр окна.
	if snap.PlayerAt != 10*41+20 {
		t.Fatalf("индекс игрока %d, ожидалось %d", snap.PlayerAt, 10*41+20)
	}
	if got := snap.Cells[snap.PlayerAt] >> cellVisShift; got != visInSight {
		t.Fatalf("клетка игрока с видимостью %d, ожидалась %d", got, visInSight)
	}
	if got := engine.Terrain(snap.Cells[snap.PlayerAt] & cellTerrainMask); got != eng.Cell(st.Player).Terrain {
		t.Fatalf("поверхность под игроком %q, ожидалась %q", got, eng.Cell(st.Player).Terrain)
	}
}

func TestSnapshotVisibilityMatchesEngine(t *testing.T) {
	eng := newTestEngine(t)
	snap := BuildSnapshot(eng, View{Cols: 31, Rows: 13})

	for y := 0; y < snap.Rows; y++ {
		for x := 0; x < snap.Cols; x++ {
			pos := engine.Vec2{X: snap.Offset.X + x, Y: snap.Offset.Y + y}
			var want int
			switch {
			case !eng.Explored(pos):
				want = visUnknown
			case eng.InSight(pos):
				want = visInSight
			default:
				want = visExplored
			}
			if got := snap.Cells[y*snap.Cols+x] >> cellVisShift; got != want {
				t.Fatalf("%s: видимость %d, ожидалась %d", pos, got, want)
			}
		}
	}
}

func TestSnapshotClampsView(t *testing.T) {
	eng := newTestEngine(t)

	small := BuildSnapshot(eng, View{Cols: 1, Rows: 1})
	if small.Cols != MinCols || small.Rows != MinRows {
		t.Fatalf("малое окно %dx%d, ожидалось %dx%d", small.Cols, small.Rows, MinCols, MinRows)
	}

	huge := BuildSnapshot(eng, View{Cols: 10_000, Rows: 10_000})
	if huge.Cols != MaxCols || huge.Rows != MaxRows {
		t.Fatalf("большое окно %dx%d, ожидалось %dx%d", huge.Cols, huge.Rows, MaxCols, MaxRows)
	}
}

func TestSnapshotFollowsPlayer(t *testing.T) {
	eng := newTestEngine(t)
	before := BuildSnapshot(eng, View{Cols: 21, Rows: 11})

	start := eng.State().Player
	moved := false
	for _, dir := range engine.AllDirections() {
		if _, err := eng.Apply(engine.Move(dir)); err != nil {
			t.Fatalf("шаг %s: %v", dir, err)
		}
		if eng.State().Player != start {
			moved = true
			break
		}
	}
	if !moved {
		t.Fatal("игрок не сдвинулся ни в одном направлении — снимок не проверить")
	}

	after := BuildSnapshot(eng, View{Cols: 21, Rows: 11})
	if after.Offset == before.Offset {
		t.Fatalf("окно не сдвинулось вслед за игроком: смещение %s", after.Offset)
	}
	if after.Player != eng.State().Player {
		t.Fatalf("в снимке игрок %s, в движке %s", after.Player, eng.State().Player)
	}
	if after.Turn != before.Turn+1 {
		t.Fatalf("ход %d, ожидался %d", after.Turn, before.Turn+1)
	}
}
