//go:build darwin || linux

package tui

import (
	"bytes"
	"fmt"
	"io"

	"gvim/internal/engine"
)

// Сколько нижних строк отдано под интерфейс: статус, сообщение, подсказка.
const footerLines = 3

// Цвета интерфейса в палитре xterm-256.
const (
	playerColor  uint8 = 226 // @ — жёлтый
	fogColor     uint8 = 236 // туман: пустая клетка на тёмном фоне
	statusColor  uint8 = 252
	messageColor uint8 = 214
	hintColor    uint8 = 245
)

// Span — один символ экрана с цветом.
//
// Кадр собирается не из escape-последовательностей, а из простых значений:
// так его можно сравнить с предыдущим (diff-рендер) и протестировать
// без терминала.
type Span struct {
	Glyph rune
	Color uint8
	Bold  bool
}

// Frame — готовый кадр: карта + три строки интерфейса.
type Frame struct {
	Rows    [][]Span
	Status  string
	Message string
	Hint    string
	Width   int
	Height  int
}

// View — внешние параметры кадра (размер терминала, сообщение, путь журнала).
type View struct {
	Width       int
	Height      int
	Message     string
	JournalPath string
}

// BuildFrame собирает кадр вокруг игрока.
//
// Терминал показывает «окно» (viewport) в мир: центр окна — игрок,
// одна клетка мира = один символ. Мир бесконечный, поэтому окно просто
// сдвигается вслед за игроком; координаты видны в строке статуса.
func BuildFrame(eng *engine.Engine, v View) *Frame {
	width := v.Width
	height := v.Height
	if width < 16 {
		width = 16
	}
	if height < 8 {
		height = 8
	}

	mapHeight := height - footerLines
	st := eng.State()
	offset := engine.Vec2{
		X: st.Player.X - width/2,
		Y: st.Player.Y - mapHeight/2,
	}

	rows := make([][]Span, mapHeight)
	for y := 0; y < mapHeight; y++ {
		row := make([]Span, width)
		for x := 0; x < width; x++ {
			pos := engine.Vec2{X: offset.X + x, Y: offset.Y + y}
			row[x] = cellSpan(eng, pos)
		}
		rows[y] = row
	}

	status := fmt.Sprintf(" шаги %d/%d   ход %d   клетка %s   %s   seed %d   открыто клеток: %d",
		st.Steps, eng.Rules().MaxSteps, st.Turn, st.Player,
		eng.Cell(st.Player).Terrain.Name(), eng.Seed(), st.ExploredCount())

	hint := " q w e ↖↑↗   a ← d →   z x ↙↘   s ↓   r — отдых   Esc — выход"
	if v.JournalPath != "" {
		hint += "   журнал: " + v.JournalPath
	}

	return &Frame{
		Rows:    rows,
		Status:  status,
		Message: v.Message,
		Hint:    hint,
		Width:   width,
		Height:  height,
	}
}

// cellSpan решает, как выглядит одна клетка с учётом тумана войны:
//   - игрок — яркий @;
//   - неизвестная клетка — пусто (туман);
//   - открытая, но не видимая сейчас — приглушённый символ поверхности;
//   - в зоне обзора — яркий жирный символ.
func cellSpan(eng *engine.Engine, pos engine.Vec2) Span {
	if pos == eng.State().Player {
		return Span{Glyph: '@', Color: playerColor, Bold: true}
	}
	if !eng.Explored(pos) {
		return Span{Glyph: ' ', Color: fogColor}
	}
	terrain := eng.Cell(pos).Terrain
	if eng.InSight(pos) {
		return Span{Glyph: terrain.Glyph(), Color: terrain.Color(), Bold: true}
	}
	return Span{Glyph: terrain.Glyph(), Color: terrain.DimColor()}
}

// Renderer рисует кадры, отправляя в терминал только изменения.
//
// Полная перерисовка 80x24 на каждое нажатие вызывает заметное мигание,
// поэтому кадр сравнивается с предыдущим и перерисовываются только
// изменившиеся символы (курсор + цвет + символ).
type Renderer struct {
	prev *Frame
	buf  bytes.Buffer
}

// NewRenderer создаёт рендерер с пустым предыдущим кадром.
func NewRenderer() *Renderer { return &Renderer{} }

// Invalidate требует полной перерисовки (после изменения размера окна).
func (r *Renderer) Invalidate() { r.prev = nil }

// Draw отправляет кадр в w. w — любой io.Writer: в игре это stdout,
// в тестах — bytes.Buffer.
func (r *Renderer) Draw(w io.Writer, f *Frame) error {
	r.buf.Reset()

	full := r.prev == nil || r.prev.Width != f.Width || r.prev.Height != f.Height
	if full {
		r.buf.WriteString("\x1b[2J")
	}

	for y := 0; y < len(f.Rows); y++ {
		for x := 0; x < f.Width; x++ {
			span := f.Rows[y][x]
			if !full && r.prev != nil && y < len(r.prev.Rows) && x < len(r.prev.Rows[y]) && r.prev.Rows[y][x] == span {
				continue
			}
			fmt.Fprintf(&r.buf, "\x1b[%d;%dH%s%c", y+1, x+1, sgr(span), span.Glyph)
		}
	}

	base := len(f.Rows) + 1
	writeFooter(&r.buf, base, f.Status, statusColor)
	writeFooter(&r.buf, base+1, f.Message, messageColor)
	writeFooter(&r.buf, base+2, f.Hint, hintColor)

	r.buf.WriteString("\x1b[0m")
	if _, err := w.Write(r.buf.Bytes()); err != nil {
		return err
	}
	r.prev = f
	return nil
}

// writeFooter пишет строку интерфейса и очищает хвост прошлой строки.
func writeFooter(buf *bytes.Buffer, row int, text string, color uint8) {
	fmt.Fprintf(buf, "\x1b[%d;1H\x1b[0m%s%s\x1b[K", row, sgr(Span{Color: color}), text)
}

// sgr собирает SGR-последовательность цвета и жирности.
// Жирность задаётся явно (1 — включить, 22 — выключить), чтобы состояние
// прошлой клетки не «протекало» на следующую.
func sgr(span Span) string {
	if span.Bold {
		return fmt.Sprintf("\x1b[1;38;5;%dm", span.Color)
	}
	return fmt.Sprintf("\x1b[22;38;5;%dm", span.Color)
}
