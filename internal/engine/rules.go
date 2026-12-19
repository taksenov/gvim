package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

// Rules — все «числа баланса» игры в одном месте.
//
// ВАЖНО: правила входят в журнал транзакций, потому что от них зависит
// результат каждой команды. Меняете правила — старые журналы перестают
// воспроизводиться, и replay обязан об этом честно сказать, а не молча
// нарисовать другой мир.
type Rules struct {
	MaxSteps       int    `json:"max_steps"`       // лимит шагов
	RestRestore    int    `json:"rest_restore"`    // сколько шагов восстанавливает отдых
	RestCaps       bool   `json:"rest_caps"`       // отдых не поднимает шаги выше лимита
	OrthogonalCost int    `json:"orthogonal_cost"` // стоимость шага вверх/вниз/влево/вправо
	DiagonalCost   int    `json:"diagonal_cost"`   // стоимость шага по диагонали
	SightRadius    int    `json:"sight_radius"`    // радиус обзора в км (клетках)
	Version        string `json:"version"`         // метка версии баланса
}

// DefaultRules — стартовый баланс. Крутите здесь или через флаги CLI.
var DefaultRules = Rules{
	MaxSteps:       100,
	RestRestore:    25,
	RestCaps:       true,
	OrthogonalCost: 1,
	DiagonalCost:   1,
	SightRadius:    3,
	Version:        "v1",
}

// Validate проверяет, что правила вообще осмысленны.
// Без этого легко получить мир, где нельзя сделать ни шагу.
func (r Rules) Validate() error {
	switch {
	case r.MaxSteps <= 0:
		return fmt.Errorf("max_steps должно быть > 0, получено %d", r.MaxSteps)
	case r.RestRestore < 0:
		return fmt.Errorf("rest_restore не может быть отрицательным, получено %d", r.RestRestore)
	case r.OrthogonalCost <= 0:
		return fmt.Errorf("orthogonal_cost должно быть > 0, получено %d", r.OrthogonalCost)
	case r.DiagonalCost <= 0:
		return fmt.Errorf("diagonal_cost должно быть > 0, получено %d", r.DiagonalCost)
	case r.SightRadius < 0:
		return fmt.Errorf("sight_radius не может быть отрицательным, получено %d", r.SightRadius)
	}
	return nil
}

// StepCost — сколько шагов стоит перемещение в направлении d.
func (r Rules) StepCost(d Direction) int {
	if d.Diagonal() {
		return r.DiagonalCost
	}
	return r.OrthogonalCost
}

// Hash — отпечаток правил. Хранится в заголовке журнала, чтобы replay
// мог отличить «тот же мир» от «мир с другими числами».
func (r Rules) Hash() string {
	data, err := json.Marshal(r)
	if err != nil {
		// json.Marshal структуры без нестандартных типов не падает.
		return "invalid"
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// DefaultNow — источник времени для журнала. В тестах подменяется
// фиксированными часами; на детерминизм игры время не влияет.
func DefaultNow() time.Time { return time.Now() }

// ShortHash укорачивает хеш для логов и подсказок.
func ShortHash(h string) string {
	if len(h) <= 12 {
		return h
	}
	return h[:12]
}
