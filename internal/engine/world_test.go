package engine

import "testing"

func TestWorldIsDeterministic(t *testing.T) {
	a := NewWorld(1234)
	b := NewWorld(1234)
	c := NewWorld(4321)

	different := 0
	for y := -20; y <= 20; y++ {
		for x := -20; x <= 20; x++ {
			p := Vec2{X: x, Y: y}
			ca, cb, cc := a.Cell(p), b.Cell(p), c.Cell(p)
			if ca != cb {
				t.Fatalf("%s: один сид дал разные клетки: %+v и %+v", p, ca, cb)
			}
			if ca.Terrain != cc.Terrain {
				different++
			}
		}
	}
	if different == 0 {
		t.Fatal("разные сиды должны давать разные карты")
	}
}

func TestWorldHasVarietyOfTerrain(t *testing.T) {
	w := NewWorld(2024)
	seen := make(map[Terrain]int)
	for y := -150; y <= 150; y += 3 {
		for x := -150; x <= 150; x += 3 {
			seen[w.Cell(Vec2{X: x, Y: y}).Terrain]++
		}
	}
	if len(seen) < 4 {
		t.Fatalf("ожидалось минимум 4 типа поверхности, получено %d: %v", len(seen), seen)
	}
	for _, terrain := range AllTerrains() {
		if seen[terrain] == 0 {
			t.Logf("предупреждение: %s не встретилась на выборке", terrain.Name())
		}
	}
}

func TestTerrainRules(t *testing.T) {
	for _, terrain := range AllTerrains() {
		if terrain.Name() == "" || terrain.Glyph() == 0 {
			t.Fatalf("%s: у поверхности нет имени или символа", terrain)
		}
		if terrain.Color() == terrain.DimColor() {
			t.Fatalf("%s: яркий и тусклый цвет должны отличаться", terrain)
		}
	}
	if TerrainWater.Passable() {
		t.Fatal("по воде ходить нельзя")
	}
	if TerrainMountains.Passable() {
		t.Fatal("по горам ходить нельзя")
	}
	if !TerrainMountains.BlocksSight() {
		t.Fatal("горы должны закрывать обзор")
	}
	for _, terrain := range []Terrain{TerrainMeadow, TerrainForest, TerrainHills} {
		if !terrain.Passable() {
			t.Fatalf("%s должна быть проходимой", terrain)
		}
	}
}

func TestStartIsAlwaysPassable(t *testing.T) {
	// Сид подбираем так, чтобы (0,0) оказалась водой: движок обязан
	// сдвинуть стартовую клетку.
	for _, seed := range []int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10} {
		eng, err := New(Config{Seed: seed})
		if err != nil {
			t.Fatalf("сид %d: %v", seed, err)
		}
		if !eng.Cell(eng.State().Player).Terrain.Passable() {
			t.Fatalf("сид %d: старт в непроходимой клетке %s", seed, eng.State().Player)
		}
	}
}

func TestLineEndpointsInclusive(t *testing.T) {
	from, to := Vec2{X: 0, Y: 0}, Vec2{X: 3, Y: 0}
	points := Line(from, to)
	if len(points) != 4 {
		t.Fatalf("ожидалось 4 клетки, получено %d", len(points))
	}
	if points[0] != from || points[len(points)-1] != to {
		t.Fatalf("линия должна включать обе крайние клетки: %v", points)
	}
}

func TestDirectionKeyMapping(t *testing.T) {
	cases := map[rune]Direction{
		'q': DirUpLeft, 'w': DirUp, 'e': DirUpRight,
		'a': DirLeft, 'd': DirRight,
		'z': DirDownLeft, 'x': DirDownRight, 's': DirDown,
	}
	for key, want := range cases {
		got, ok := DirectionForKey(key)
		if !ok || got != want {
			t.Fatalf("клавиша %q: получено %s, ожидалось %s", key, got, want)
		}
	}
	if _, ok := DirectionForKey('r'); ok {
		t.Fatal("r — команда отдыха, а не направление")
	}
}
