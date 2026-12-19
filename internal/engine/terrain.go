package engine

import "fmt"

// Terrain — тип поверхности клетки. Клетка неделима: 1 км x 1 км.
type Terrain uint8

const (
	TerrainWater Terrain = iota
	TerrainMeadow
	TerrainForest
	TerrainHills
	TerrainMountains
)

// terrainInfo — всё, что движку надо знать про тип поверхности:
// как её рисовать, можно ли по ней идти и закрывает ли она обзор.
type terrainInfo struct {
	glyph  rune   // символ для терминала
	name   string // подпись для человека
	color  uint8  // цвет символа (палитра xterm-256), когда клетка в обзоре
	dim    uint8  // цвет символа, когда клетка открыта, но вне обзора
	pass   bool   // можно ли войти в клетку
	opaque bool   // закрывает ли клетка линию обзора
}

var terrains = [...]terrainInfo{
	TerrainWater:     {glyph: '~', name: "вода", color: 45, dim: 24, pass: false, opaque: false},
	TerrainMeadow:    {glyph: '.', name: "луг", color: 118, dim: 64, pass: true, opaque: false},
	TerrainForest:    {glyph: '♣', name: "лес", color: 34, dim: 22, pass: true, opaque: false},
	TerrainHills:     {glyph: '^', name: "холмы", color: 179, dim: 94, pass: true, opaque: false},
	TerrainMountains: {glyph: '▲', name: "горы", color: 250, dim: 240, pass: false, opaque: true},
}

// Valid сообщает, что значение известно движку (защита от мусора из журнала).
func (t Terrain) Valid() bool { return int(t) < len(terrains) }

func (t Terrain) info() terrainInfo {
	if t.Valid() {
		return terrains[t]
	}
	return terrains[TerrainMountains]
}

// Glyph — символ клетки в терминале.
func (t Terrain) Glyph() rune { return t.info().glyph }

// Name — человекочитаемое имя: "вода", "луг", "лес", "холмы", "горы".
func (t Terrain) Name() string { return t.info().name }

// Passable — можно ли шагнуть в клетку.
func (t Terrain) Passable() bool { return t.info().pass }

// BlocksSight — закрывает ли клетка линию обзора (туман войны).
func (t Terrain) BlocksSight() bool { return t.info().opaque }

// Color — яркий цвет для клетки в зоне обзора.
func (t Terrain) Color() uint8 { return t.info().color }

// DimColor — приглушённый цвет для открытой, но не видимой сейчас клетки.
func (t Terrain) DimColor() uint8 { return t.info().dim }

func (t Terrain) String() string { return t.Name() }

// MarshalText пишет в JSON имя типа поверхности, а не число —
// журнал транзакций должен читаться глазами.
func (t Terrain) MarshalText() ([]byte, error) {
	return []byte(t.info().name), nil
}

// UnmarshalText разбирает имя типа поверхности.
func (t *Terrain) UnmarshalText(text []byte) error {
	name := string(text)
	for i := range terrains {
		if terrains[i].name == name {
			*t = Terrain(i)
			return nil
		}
	}
	return fmt.Errorf("неизвестный тип поверхности %q", name)
}

// AllTerrains перечисляет все типы поверхности в стабильном порядке.
func AllTerrains() []Terrain {
	out := make([]Terrain, len(terrains))
	for i := range terrains {
		out[i] = Terrain(i)
	}
	return out
}
