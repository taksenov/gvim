package engine

import "fmt"

// CmdKind — тип команды. Команда — это намерение игрока, а не результат:
// движок сам решает, применить его или отклонить.
type CmdKind string

const (
	CmdMove CmdKind = "move"
	CmdRest CmdKind = "rest"
	CmdQuit CmdKind = "quit"
)

// Command — одна команда игрока. Это же содержимое попадает в журнал.
type Command struct {
	Kind CmdKind   `json:"kind"`
	Dir  Direction `json:"dir,omitempty"`
}

// Move создаёт команду шага в направлении d.
func Move(d Direction) Command { return Command{Kind: CmdMove, Dir: d} }

// RestCommand создаёт команду отдыха (восстанавливает шаги).
func RestCommand() Command { return Command{Kind: CmdRest} }

// QuitCommand создаёт команду выхода из игры.
func QuitCommand() Command { return Command{Kind: CmdQuit} }

// Validate проверяет, что команду вообще можно исполнять.
// Ошибка здесь — это баг вызывающего кода, а не игровое событие:
// игровые отказы возвращаются как Event с видом EventRejected.
func (c Command) Validate() error {
	switch c.Kind {
	case CmdMove:
		if !c.Dir.Valid() {
			return fmt.Errorf("move: неизвестное направление %d", c.Dir)
		}
	case CmdRest, CmdQuit:
	default:
		return fmt.Errorf("неизвестная команда %q", c.Kind)
	}
	return nil
}

func (c Command) String() string {
	if c.Kind == CmdMove {
		return "move:" + c.Dir.String()
	}
	return string(c.Kind)
}

// Result — итог транзакции: применена целиком или откатилась без изменений.
type Result string

const (
	ResultCommit Result = "commit" // состояние изменено
	ResultReject Result = "reject" // команда отклонена, состояние не тронуто
)

// EventKind — что произошло в результате команды.
type EventKind string

const (
	EventMoved    EventKind = "moved"
	EventRested   EventKind = "rested"
	EventRejected EventKind = "rejected"
	EventQuit     EventKind = "quit"
)

// Event — факт, случившийся в игре. Движок возвращает события наружу,
// чтобы интерфейс/логгер могли показать их, не заглядывая внутрь состояния.
type Event struct {
	Kind       EventKind
	Dir        Direction
	From       Vec2
	To         Vec2
	Terrain    Terrain
	Steps      int // остаток шагов после события
	MaxSteps   int
	Turn       int
	Discovered int // сколько новых клеток открыто из тумана
	Reason     string
}

// Text — готовая фраза для строки сообщений в интерфейсе.
func (ev Event) Text() string {
	switch ev.Kind {
	case EventMoved:
		text := fmt.Sprintf("шаг %s → %s, %s", ev.Dir.Title(), ev.To, ev.Terrain.Name())
		if ev.Discovered > 0 {
			text += fmt.Sprintf(", открыто клеток: %d", ev.Discovered)
		}
		return fmt.Sprintf("%s (шагов %d/%d)", text, ev.Steps, ev.MaxSteps)
	case EventRested:
		return fmt.Sprintf("отдых: шаги восстановлены до %d/%d", ev.Steps, ev.MaxSteps)
	case EventRejected:
		return "отказ: " + ev.Reason
	case EventQuit:
		return "выход из игры"
	}
	return ""
}
