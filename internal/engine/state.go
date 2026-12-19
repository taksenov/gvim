package engine

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"sort"
)

// Status — состояние игровой сессии.
type Status string

const (
	StatusPlaying Status = "playing"
	StatusQuit    Status = "quit"
)

// GameState — ВСЁ изменяемое состояние игры. Больше ничего не меняется:
// ни глобальных переменных, ни файлов, ни времени внутри.
//
// Именно из-за этого свойства журнал транзакций размером в одну команду
// на ход достаточен, чтобы восстановить сессию целиком: состояние —
// чистая функция от (seed, start, rules, список команд).
type GameState struct {
	Seed   int64             `json:"seed"`
	Player Vec2              `json:"player"`
	Facing Direction         `json:"facing"`
	Turn   int               `json:"turn"`  // номер хода; отклонённые команды ход не двигают
	Steps  int               `json:"steps"` // остаток шагов
	Moves  int               `json:"moves"` // удачных перемещений
	Rests  int               `json:"rests"` // команды отдыха
	Known  map[Vec2]struct{} `json:"known"` // какие клетки уже открыты из тумана
	Status Status            `json:"status"`
}

func newState(seed int64, rules Rules, start Vec2) *GameState {
	return &GameState{
		Seed:   seed,
		Player: start,
		Steps:  rules.MaxSteps,
		Known:  make(map[Vec2]struct{}),
		Status: StatusPlaying,
	}
}

// Explored сообщает, открыта ли клетка (туман войны).
func (s *GameState) Explored(p Vec2) bool {
	_, ok := s.Known[p]
	return ok
}

// Reveal открывает клетку. Возвращает true, если она была под туманом.
func (s *GameState) Reveal(p Vec2) bool {
	if s.Explored(p) {
		return false
	}
	s.Known[p] = struct{}{}
	return true
}

// Clone делает полную копию состояния (карта исследования копируется,
// а не шарится). Нужно для тестов и для «снимков» состояния.
func (s *GameState) Clone() *GameState {
	c := *s
	c.Known = make(map[Vec2]struct{}, len(s.Known))
	for p := range s.Known {
		c.Known[p] = struct{}{}
	}
	return &c
}

// ExploredCount — сколько клеток уже открыто.
func (s *GameState) ExploredCount() int { return len(s.Known) }

// Hash — канонический отпечаток состояния.
//
// Считается по бинарному представлению всех полей (карта исследования
// обходится в отсортированном по координатам порядке), поэтому:
//   - одинаковые сессии дают одинаковый хеш;
//   - журнал может хранить хеш после каждой транзакции;
//   - replay проверяет, что воспроизвёл ровно то же состояние.
func (s *GameState) Hash() string {
	h := sha256.New()
	var buf [8]byte
	writeInt := func(v int64) {
		binary.LittleEndian.PutUint64(buf[:], uint64(v))
		h.Write(buf[:])
	}

	writeInt(s.Seed)
	writeInt(int64(s.Player.X))
	writeInt(int64(s.Player.Y))
	writeInt(int64(s.Facing))
	writeInt(int64(s.Turn))
	writeInt(int64(s.Steps))
	writeInt(int64(s.Moves))
	writeInt(int64(s.Rests))
	h.Write([]byte(s.Status))
	h.Write([]byte{0})

	keys := make([]Vec2, 0, len(s.Known))
	for p := range s.Known {
		keys = append(keys, p)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].X != keys[j].X {
			return keys[i].X < keys[j].X
		}
		return keys[i].Y < keys[j].Y
	})
	for _, p := range keys {
		writeInt(int64(p.X))
		writeInt(int64(p.Y))
	}
	return hex.EncodeToString(h.Sum(nil))
}
