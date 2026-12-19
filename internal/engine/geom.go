package engine

import "fmt"

// Vec2 — координата клетки мира.
//
// Одна клетка = 1x1 километр, поэтому X и Y — это километры от начала
// координат. X растёт вправо (восток), Y растёт вниз (юг) — так же, как
// строки на экране терминала. Это сознательное решение: игроку не нужно
// держать в голове переворот оси при чтении карты.
type Vec2 struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// Add складывает координаты покомпонентно.
func (v Vec2) Add(o Vec2) Vec2 { return Vec2{X: v.X + o.X, Y: v.Y + o.Y} }

// Sub вычитает координаты покомпонентно.
func (v Vec2) Sub(o Vec2) Vec2 { return Vec2{X: v.X - o.X, Y: v.Y - o.Y} }

func (v Vec2) String() string { return fmt.Sprintf("(%d,%d)", v.X, v.Y) }

// Direction — одно из восьми направлений движения.
type Direction uint8

const (
	DirNone Direction = iota
	DirUpLeft
	DirUp
	DirUpRight
	DirLeft
	DirRight
	DirDownLeft
	DirDown
	DirDownRight
)

// directionInfo — статическое описание направления: смещение в клетках,
// машинное имя (для журнала) и подпись для человека.
type directionInfo struct {
	delta    Vec2
	name     string
	title    string
	diagonal bool
}

var directions = map[Direction]directionInfo{
	DirUpLeft:    {delta: Vec2{X: -1, Y: -1}, name: "up-left", title: "влево-вверх", diagonal: true},
	DirUp:        {delta: Vec2{X: 0, Y: -1}, name: "up", title: "вверх", diagonal: false},
	DirUpRight:   {delta: Vec2{X: 1, Y: -1}, name: "up-right", title: "вправо-вверх", diagonal: true},
	DirLeft:      {delta: Vec2{X: -1, Y: 0}, name: "left", title: "влево", diagonal: false},
	DirRight:     {delta: Vec2{X: 1, Y: 0}, name: "right", title: "вправо", diagonal: false},
	DirDownLeft:  {delta: Vec2{X: -1, Y: 1}, name: "down-left", title: "влево-вниз", diagonal: true},
	DirDown:      {delta: Vec2{X: 0, Y: 1}, name: "down", title: "вниз", diagonal: false},
	DirDownRight: {delta: Vec2{X: 1, Y: 1}, name: "down-right", title: "вправо-вниз", diagonal: true},
}

// keyBindings — раскладка по клавишам (ТЗ):
//
//	q w e     ↖ ↑ ↗
//	 a   d    ←   →
//	z x       ↙ ↘
//	  s          ↓ (шаг вниз вынесен на s, чтобы ряд был привычным)
var keyBindings = map[rune]Direction{
	'q': DirUpLeft,
	'w': DirUp,
	'e': DirUpRight,
	'a': DirLeft,
	'd': DirRight,
	'z': DirDownLeft,
	'x': DirDownRight,
	's': DirDown,
}

// Valid сообщает, что направление не DirNone и известно движку.
func (d Direction) Valid() bool {
	_, ok := directions[d]
	return ok
}

// Delta — смещение направления в клетках.
func (d Direction) Delta() Vec2 { return directions[d].delta }

// Diagonal сообщает, идёт ли шаг по диагонали.
func (d Direction) Diagonal() bool { return directions[d].diagonal }

// String — машинное имя направления (используется в журнале транзакций).
func (d Direction) String() string {
	if info, ok := directions[d]; ok {
		return info.name
	}
	return "none"
}

// Title — подпись направления для человека.
func (d Direction) Title() string {
	if info, ok := directions[d]; ok {
		return info.title
	}
	return "никуда"
}

// ParseDirection восстанавливает направление по машинному имени.
func ParseDirection(name string) (Direction, bool) {
	for d, info := range directions {
		if info.name == name {
			return d, true
		}
	}
	return DirNone, false
}

// DirectionForKey переводит нажатую клавишу в направление.
func DirectionForKey(r rune) (Direction, bool) {
	d, ok := keyBindings[r]
	return d, ok
}

// DirectionKeys — копия раскладки (нужна подсказке в интерфейсе и тестам).
func DirectionKeys() map[rune]Direction {
	out := make(map[rune]Direction, len(keyBindings))
	for k, v := range keyBindings {
		out[k] = v
	}
	return out
}

// AllDirections перечисляет направления в стабильном порядке — тестам
// и внешнему коду нужен детерминированный обход.
func AllDirections() []Direction {
	out := make([]Direction, 0, len(directions))
	for d := DirUpLeft; d <= DirDownRight; d++ {
		if d.Valid() {
			out = append(out, d)
		}
	}
	return out
}

// Line возвращает клетки линии Брезенхэма от from до to включительно.
//
// Нужна для проверки видимости и для луча обзора: клетка видна, если между
// игроком и клеткой нет препятствий, закрывающих обзор.
func Line(from, to Vec2) []Vec2 {
	dx := absInt(to.X - from.X)
	dy := -absInt(to.Y - from.Y)
	sx, sy := 1, 1
	if from.X > to.X {
		sx = -1
	}
	if from.Y > to.Y {
		sy = -1
	}
	err := dx + dy
	x, y := from.X, from.Y
	points := make([]Vec2, 0, dx-dy+1)
	for {
		points = append(points, Vec2{X: x, Y: y})
		if x == to.X && y == to.Y {
			break
		}
		e2 := 2 * err
		if e2 >= dy {
			err += dy
			x += sx
		}
		if e2 <= dx {
			err += dx
			y += sy
		}
	}
	return points
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
