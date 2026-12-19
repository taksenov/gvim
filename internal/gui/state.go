// Package gui — второй фронтенд gvim: та же игра в отдельном окне.
//
// Терминальному интерфейсу нужен TTY и posix-терминал; GUI вместо этого
// поднимает локальный HTTP-сервер на 127.0.0.1 и рисует состояние в canvas
// в окне браузера. Движок общий: команды проходят через тот же
// engine.Apply и тот же журнал, поэтому GUI-сессию проверяют те же
// replay/verify, а `resume` продолжает её на любом из двух фронтендов.
package gui

import (
	"gvim/internal/engine"
)

// Видимость клетки в снимке: клиент рисует туман, приглушённые и яркие клетки.
const (
	visUnknown  = 0 // под туманом войны
	visExplored = 1 // открыта, но сейчас вне обзора
	visInSight  = 2 // в зоне обзора (радиус + линия видимости)
)

// Код клетки в Snapshot.Cells: младшие 3 бита — поверхность (engine.Terrain),
// старшие — видимость. Так снимок остаётся компактным (по одному числу
// на клетку), а клиенту не нужны координаты: он идёт по массиву построчно.
const (
	cellTerrainMask = 0x7
	cellVisShift    = 3
)

// Пределы размера окна карты: клиент присылает свои размеры, сервер их
// зажимает, чтобы один запрос не мог потребовать мегабайты JSON.
const (
	MinCols = 16
	MaxCols = 240
	MinRows = 8
	MaxRows = 160
)

// View — размер окна карты в клетках (без нижних строк интерфейса).
type View struct {
	Cols int
	Rows int
}

// Snapshot — всё, что нужно клиенту, чтобы нарисовать кадр.
//
// Это проекция состояния движка, а не само состояние: карта уже нарезана
// окном вокруг игрока, туман войны разложен в коды клеток, тексты собраны
// здесь же — клиентский JS не знает ни правил, ни геометрии мира.
type Snapshot struct {
	Seed     int64         `json:"seed"`
	Cols     int           `json:"cols"`
	Rows     int           `json:"rows"`
	Offset   engine.Vec2   `json:"offset"` // координата левого верхнего угла окна
	Player   engine.Vec2   `json:"player"`
	PlayerAt int           `json:"player_at"` // индекс клетки игрока в Cells
	Terrain  string        `json:"terrain"`   // поверхность под игроком
	Facing   string        `json:"facing"`
	Steps    int           `json:"steps"`
	MaxSteps int           `json:"max_steps"`
	Turn     int           `json:"turn"`
	Moves    int           `json:"moves"`
	Rests    int           `json:"rests"`
	Explored int           `json:"explored"`
	Status   string        `json:"status"`
	Sequence uint64        `json:"sequence"` // сколько транзакций в журнале
	Journal  string        `json:"journal"`
	Message  string        `json:"message"` // последнее событие/отказ
	Hint     string        `json:"hint"`    // подсказка по управлению
	Cells    []int         `json:"cells"`
	Rules    SnapshotRules `json:"rules"`
}

// SnapshotRules — правила из шапки журнала, ради которых клиенту
// незачем доверять своим константам.
type SnapshotRules struct {
	SightRadius int `json:"sight_radius"`
}

// Clamp ограничивает размер окна разумными пределами.
func (v View) Clamp() View {
	if v.Cols < MinCols {
		v.Cols = MinCols
	}
	if v.Cols > MaxCols {
		v.Cols = MaxCols
	}
	if v.Rows < MinRows {
		v.Rows = MinRows
	}
	if v.Rows > MaxRows {
		v.Rows = MaxRows
	}
	return v
}

// BuildSnapshot нарезает окно мира вокруг игрока.
//
// Геометрия та же, что в терминале (internal/tui.BuildFrame): игрок
// в центре окна, одна клетка мира = одна клетка экрана.
func BuildSnapshot(eng *engine.Engine, view View) Snapshot {
	view = view.Clamp()
	st := eng.State()

	offset := engine.Vec2{
		X: st.Player.X - view.Cols/2,
		Y: st.Player.Y - view.Rows/2,
	}

	cells := make([]int, view.Cols*view.Rows)
	for y := 0; y < view.Rows; y++ {
		for x := 0; x < view.Cols; x++ {
			pos := engine.Vec2{X: offset.X + x, Y: offset.Y + y}
			cells[y*view.Cols+x] = cellCode(eng, pos)
		}
	}

	return Snapshot{
		Seed:     eng.Seed(),
		Cols:     view.Cols,
		Rows:     view.Rows,
		Offset:   offset,
		Player:   st.Player,
		PlayerAt: (st.Player.Y-offset.Y)*view.Cols + (st.Player.X - offset.X),
		Terrain:  eng.Cell(st.Player).Terrain.Name(),
		Facing:   st.Facing.String(),
		Steps:    st.Steps,
		MaxSteps: eng.Rules().MaxSteps,
		Turn:     st.Turn,
		Moves:    st.Moves,
		Rests:    st.Rests,
		Explored: st.ExploredCount(),
		Status:   string(st.Status),
		Sequence: eng.Sequence(),
		Hint:     "q w e ↖↑↗   a ← d →   z x ↙↘   s ↓   r — отдых   Esc — выход",
		Cells:    cells,
		Rules:    SnapshotRules{SightRadius: eng.Rules().SightRadius},
	}
}

// cellCode кодирует клетку: поверхность + видимость для тумана войны.
// Тип int, а не byte: []byte encoding/json пишет в base64, а клиенту нужны
// обычные числа в массиве.
func cellCode(eng *engine.Engine, pos engine.Vec2) int {
	if !eng.Explored(pos) {
		return visUnknown << cellVisShift
	}
	vis := visExplored
	if eng.InSight(pos) {
		vis = visInSight
	}
	return int(eng.Cell(pos).Terrain)&cellTerrainMask | vis<<cellVisShift
}
