package engine

import (
	"fmt"
	"time"
)

// Transaction — запись журнала транзакций (WAL).
//
// Одна транзакция = одна команда игрока и её итог. Журнал содержит
// достаточно информации, чтобы (а) проиграть сессию заново, (б) проверить
// целостность: prev_hash связывает записи в цепочку, а state_hash
// фиксирует результат каждой команды.
type Transaction struct {
	Seq        uint64    `json:"seq"`
	Turn       int       `json:"turn"`
	Kind       string    `json:"kind"`
	Dir        string    `json:"dir,omitempty"`
	Result     Result    `json:"result"`
	Reason     string    `json:"reason,omitempty"`
	From       Vec2      `json:"from"`
	To         Vec2      `json:"to"`
	Steps      int       `json:"steps"` // остаток шагов после транзакции
	Discovered int       `json:"discovered,omitempty"`
	StateHash  string    `json:"state_hash"`
	PrevHash   string    `json:"prev_hash"`
	At         time.Time `json:"at"`
}

// Command восстанавливает команду из транзакции — так работает replay.
func (tx Transaction) Command() (Command, error) {
	switch CmdKind(tx.Kind) {
	case CmdMove:
		dir, ok := ParseDirection(tx.Dir)
		if !ok {
			return Command{}, fmt.Errorf("транзакция #%d: неизвестное направление %q", tx.Seq, tx.Dir)
		}
		return Move(dir), nil
	case CmdRest:
		return RestCommand(), nil
	case CmdQuit:
		return QuitCommand(), nil
	}
	return Command{}, fmt.Errorf("транзакция #%d: неизвестная команда %q", tx.Seq, tx.Kind)
}

// Sink — приёмник журнала. Движок не знает, файл это, память или
// сокет: он просто отдаёт транзакции наружу (интерфейс = точка расширения).
type Sink interface {
	AppendTx(Transaction) error
}

// Config — параметры создания движка.
type Config struct {
	Rules Rules
	World WorldMap // nil — процедурный мир от Seed
	Seed  int64
	Start Vec2 // желаемая стартовая клетка (0,0 по умолчанию)
	Now   func() time.Time
	Sink  Sink
}

// Engine — игровой движок.
//
// Разделение ответственности:
//   - Engine хранит состояние и правила, проверяет команды и пишет журнал;
//   - Engine НИЧЕГО не знает про терминал, клавиши и цвета;
//   - TUI (internal/tui) — тонкий слой: ввод → Command, состояние → отрисовка.
//
// Такое разделение и есть смысл «движка»: игру можно гонять тестами
// без TTY, а интерфейс можно заменить (терминал, веб, вообще без UI).
type Engine struct {
	rules     Rules
	world     WorldMap
	state     *GameState
	sink      Sink
	now       func() time.Time
	seq       uint64
	prevHash  string
	startHash string
}

// New создаёт движок и готовит стартовое состояние: находит проходимую
// клетку рядом со Start и раскрывает стартовую зону обзора.
func New(cfg Config) (*Engine, error) {
	rules := cfg.Rules
	if rules == (Rules{}) {
		rules = DefaultRules
	}
	if err := rules.Validate(); err != nil {
		return nil, fmt.Errorf("правила: %w", err)
	}

	world := cfg.World
	if world == nil {
		world = NewWorld(cfg.Seed)
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}

	start, err := findStart(world, cfg.Start)
	if err != nil {
		return nil, err
	}

	e := &Engine{
		rules: rules,
		world: world,
		state: newState(cfg.Seed, rules, start),
		sink:  cfg.Sink,
		now:   now,
	}
	e.reveal()
	e.startHash = e.state.Hash()
	e.prevHash = e.startHash
	return e, nil
}

// Rules возвращает действующие правила.
func (e *Engine) Rules() Rules { return e.rules }

// Seed возвращает сид мира.
func (e *Engine) Seed() int64 { return e.state.Seed }

// State отдаёт состояние ТОЛЬКО на чтение: менять его снаружи нельзя,
// иначе ломается основной инвариант «состояние меняется лишь транзакцией».
func (e *Engine) State() *GameState { return e.state }

// Cell возвращает клетку мира.
func (e *Engine) Cell(p Vec2) Cell { return e.world.Cell(p) }

// Explored — открыта ли клетка (для отрисовки тумана войны).
func (e *Engine) Explored(p Vec2) bool { return e.state.Explored(p) }

// InSight — видна ли клетка прямо сейчас (радиус обзора + линия видимости).
func (e *Engine) InSight(p Vec2) bool {
	r := e.rules.SightRadius
	d := p.Sub(e.state.Player)
	if d.X*d.X+d.Y*d.Y > r*r {
		return false
	}
	if p == e.state.Player {
		return true
	}
	return e.sightClear(e.state.Player, p)
}

// StartHash — хеш стартового состояния (пишется в шапку журнала).
func (e *Engine) StartHash() string { return e.startHash }

// PrevHash — хеш последней записанной транзакции (или стартового состояния).
func (e *Engine) PrevHash() string { return e.prevHash }

// Sequence — сколько транзакций уже записано.
func (e *Engine) Sequence() uint64 { return e.seq }

// AttachSink подключает журнал после создания движка: шапке журнала нужен
// StartHash, а он появляется только после New.
func (e *Engine) AttachSink(sink Sink) { e.sink = sink }

// Apply — единственный способ изменить игру. Это и есть транзакция:
//
//	валидация → мутация состояния → расчёт хеша → запись в журнал.
//
// Если команду нельзя применить по игровым причинам, состояние остаётся
// байт-в-байт прежним, а транзакция помечается как reject (отказ тоже
// полезен в журнале: видно, что игрок пытался сделать).
func (e *Engine) Apply(cmd Command) ([]Event, error) {
	if err := cmd.Validate(); err != nil {
		return nil, err
	}

	st := e.state
	tx := Transaction{
		Seq:      e.seq + 1,
		Turn:     st.Turn,
		Kind:     string(cmd.Kind),
		From:     st.Player,
		To:       st.Player,
		Steps:    st.Steps,
		PrevHash: e.prevHash,
		At:       e.now(),
	}

	var events []Event
	switch cmd.Kind {
	case CmdMove:
		events = e.applyMove(cmd.Dir, &tx)
	case CmdRest:
		events = e.applyRest(&tx)
	case CmdQuit:
		events = e.applyQuit(&tx)
	}

	if tx.Result == "" {
		tx.Result = ResultCommit
	}
	tx.StateHash = st.Hash()

	if err := e.recordTx(&tx); err != nil {
		return events, err
	}
	return events, nil
}

func (e *Engine) applyMove(dir Direction, tx *Transaction) []Event {
	st := e.state
	if st.Status != StatusPlaying {
		return rejectTx(tx, "игра уже завершена")
	}

	target := st.Player.Add(dir.Delta())
	tx.Dir = dir.String()
	tx.To = target

	cell := e.world.Cell(target)
	if !cell.Terrain.Passable() {
		return rejectTx(tx, fmt.Sprintf("непроходимо: %s %s", cell.Terrain.Name(), target))
	}

	cost := e.rules.StepCost(dir)
	if st.Steps < cost {
		return rejectTx(tx, fmt.Sprintf("не хватает шагов (осталось %d, нужно %d) — отдохните (r)", st.Steps, cost))
	}

	st.Steps -= cost
	st.Player = target
	st.Facing = dir
	st.Moves++
	st.Turn++
	discovered := e.reveal()

	tx.Steps = st.Steps
	tx.Discovered = discovered

	return []Event{{
		Kind:       EventMoved,
		Dir:        dir,
		From:       tx.From,
		To:         target,
		Terrain:    cell.Terrain,
		Steps:      st.Steps,
		MaxSteps:   e.rules.MaxSteps,
		Turn:       st.Turn,
		Discovered: discovered,
	}}
}

func (e *Engine) applyRest(tx *Transaction) []Event {
	st := e.state
	if st.Status != StatusPlaying {
		return rejectTx(tx, "игра уже завершена")
	}
	if e.rules.RestCaps && st.Steps >= e.rules.MaxSteps {
		return rejectTx(tx, "лимит шагов и так полный")
	}

	before := st.Steps
	st.Steps += e.rules.RestRestore
	if e.rules.RestCaps && st.Steps > e.rules.MaxSteps {
		st.Steps = e.rules.MaxSteps
	}
	if st.Steps == before {
		return rejectTx(tx, "отдых ничего не восстановил")
	}

	st.Rests++
	st.Turn++
	tx.Steps = st.Steps

	return []Event{{
		Kind:     EventRested,
		From:     st.Player,
		To:       st.Player,
		Steps:    st.Steps,
		MaxSteps: e.rules.MaxSteps,
		Turn:     st.Turn,
	}}
}

func (e *Engine) applyQuit(tx *Transaction) []Event {
	st := e.state
	if st.Status != StatusPlaying {
		return rejectTx(tx, "игра уже завершена")
	}
	st.Status = StatusQuit
	return []Event{{
		Kind:  EventQuit,
		From:  st.Player,
		To:    st.Player,
		Steps: st.Steps,
		Turn:  st.Turn,
	}}
}

// rejectTx помечает транзакцию отклонённой. Состояние при этом не менялось.
func rejectTx(tx *Transaction, reason string) []Event {
	tx.Result = ResultReject
	tx.Reason = reason
	return []Event{{
		Kind:   EventRejected,
		From:   tx.From,
		To:     tx.To,
		Steps:  tx.Steps,
		Turn:   tx.Turn,
		Reason: reason,
	}}
}

// recordTx продвигает цепочку хешей и отправляет транзакцию в журнал.
func (e *Engine) recordTx(tx *Transaction) error {
	e.seq = tx.Seq
	e.prevHash = tx.StateHash
	if e.sink == nil {
		return nil
	}
	if err := e.sink.AppendTx(*tx); err != nil {
		return fmt.Errorf("журнал транзакций: %w", err)
	}
	return nil
}

// reveal открывает всё, что игрок видит из текущей позиции,
// и возвращает число новых открытых клеток.
func (e *Engine) reveal() int {
	r := e.rules.SightRadius
	center := e.state.Player
	opened := 0
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			if dx*dx+dy*dy > r*r {
				continue
			}
			p := Vec2{X: center.X + dx, Y: center.Y + dy}
			if p != center && !e.sightClear(center, p) {
				continue
			}
			if e.state.Reveal(p) {
				opened++
			}
		}
	}
	return opened
}

// sightClear проверяет линию обзора: горы закрывают вид на клетки за собой.
func (e *Engine) sightClear(from, to Vec2) bool {
	points := Line(from, to)
	for i := 1; i < len(points)-1; i++ {
		if e.world.Cell(points[i]).Terrain.BlocksSight() {
			return false
		}
	}
	return true
}

// findStart ищет ближайшую проходимую клетку к желаемой стартовой.
// Игрок не должен появляться посреди моря или в горах.
func findStart(world WorldMap, preferred Vec2) (Vec2, error) {
	if world.Cell(preferred).Terrain.Passable() {
		return preferred, nil
	}
	const maxRadius = 64
	for r := 1; r <= maxRadius; r++ {
		for dy := -r; dy <= r; dy++ {
			for dx := -r; dx <= r; dx++ {
				if absInt(dx) != r && absInt(dy) != r {
					continue // обходим только «кольцо» радиуса r
				}
				p := Vec2{X: preferred.X + dx, Y: preferred.Y + dy}
				if world.Cell(p).Terrain.Passable() {
					return p, nil
				}
			}
		}
	}
	return preferred, fmt.Errorf("рядом с %s нет проходимой клетки (радиус %d км)", preferred, maxRadius)
}
