package engine

import "math"

// Cell — всё, что движок знает про конкретную клетку мира.
type Cell struct {
	Pos       Vec2
	Terrain   Terrain
	Elevation float64 // 0..1, условная высота
	Moisture  float64 // 0..1, условная влажность
}

// WorldMap — источник клеток мира.
//
// Движок работает не с готовой картой в памяти, а с этой функцией:
// мир бесконечный и целиком не хранится. Благодаря этому состояние игры
// в журнале сводится к сиду, а карта всегда воспроизводится одинаково.
type WorldMap interface {
	Cell(p Vec2) Cell
}

// ProceduralWorld — процедурная карта: клетка — чистая функция от
// координат и сида. Никакого состояния, никаких горутин, никакого рандома
// из глобального источника — только хеши и интерполяция.
type ProceduralWorld struct {
	seed int64
}

// NewWorld создаёт процедурный мир с заданным сидом.
func NewWorld(seed int64) *ProceduralWorld { return &ProceduralWorld{seed: seed} }

// Seed возвращает сид мира.
func (w *ProceduralWorld) Seed() int64 { return w.seed }

// Cell считает клетку: две октавы высоты + отдельная карта влажности.
// Крупные объекты (моря, горные хребты) — это низкочастотная октава,
// мелкие подробности — высокочастотная.
func (w *ProceduralWorld) Cell(p Vec2) Cell {
	x, y := float64(p.X), float64(p.Y)
	elevation := 0.62*w.valueNoise(x/17, y/17, 1) +
		0.28*w.valueNoise(x/6, y/6, 2) +
		0.10*w.valueNoise(x/2.5, y/2.5, 3)
	moisture := w.valueNoise(x/11+31.7, y/11-17.3, 4)
	return Cell{
		Pos:       p,
		Terrain:   classifyTerrain(elevation, moisture),
		Elevation: elevation,
		Moisture:  moisture,
	}
}

// classifyTerrain переводит «сырые» числа в тип поверхности.
// Пороги — часть правил мира: их можно двигать, но при смене сида
// карта всё равно другая, поэтому баланс проверяется тестами.
func classifyTerrain(elevation, moisture float64) Terrain {
	switch {
	case elevation < 0.34:
		return TerrainWater
	case elevation > 0.78:
		return TerrainMountains
	case elevation > 0.66:
		return TerrainHills
	case moisture > 0.55:
		return TerrainForest
	default:
		return TerrainMeadow
	}
}

// valueNoise — value-noise на решётке с билинейной интерполяцией
// и smoothstep-сглаживанием координат внутри ячейки решётки.
func (w *ProceduralWorld) valueNoise(x, y float64, salt uint64) float64 {
	x0, y0 := math.Floor(x), math.Floor(y)
	fx, fy := smoothStep(x-x0), smoothStep(y-y0)
	ix, iy := int64(x0), int64(y0)

	v00 := w.lattice(ix, iy, salt)
	v10 := w.lattice(ix+1, iy, salt)
	v01 := w.lattice(ix, iy+1, salt)
	v11 := w.lattice(ix+1, iy+1, salt)

	return lerp(lerp(v00, v10, fx), lerp(v01, v11, fx), fy)
}

// lattice — детерминированное «случайное» число в [0,1) для точки решётки.
func (w *ProceduralWorld) lattice(x, y int64, salt uint64) float64 {
	h := hash64(uint64(x), uint64(y), uint64(w.seed), salt)
	return float64(h>>11) / float64(uint64(1)<<53)
}

func smoothStep(t float64) float64 { return t * t * (3 - 2*t) }

func lerp(a, b, t float64) float64 { return a + (b-a)*t }

// hash64 — перемешивание четырёх чисел (splitmix-финализатор).
// Главное свойство: одинаковый вход всегда даёт одинаковый выход
// на любой платформе и в любой версии Go.
func hash64(a, b, c, d uint64) uint64 {
	h := a*0x9E3779B97F4A7C15 ^ b*0xC2B2AE3D27D4EB4F ^ c*0x165667B19E3779F9 ^ d*0x27D4EB2F165667C5
	h ^= h >> 33
	h *= 0xff51afd7ed558ccd
	h ^= h >> 29
	h *= 0xc4ceb9fe1a85ec53
	h ^= h >> 32
	return h
}
