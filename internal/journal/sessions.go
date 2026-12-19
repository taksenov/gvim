package journal

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// DefaultDir — каталог, куда main по умолчанию пишет журналы сессий.
const DefaultDir = "sessions"

// Session — краткие сведения об одном журнале: достаточно, чтобы выбрать,
// какую сессию продолжать.
//
// Err != nil означает, что журнал не читается (битый или чужой): такая
// запись остаётся в списке, чтобы игрок видел, почему сессии нет.
type Session struct {
	Path    string
	Header  Header
	TxCount int
	ModTime time.Time
	Err     error // почему журнал не читается; тогда Header и TxCount пусты
}

// Valid сообщает, что журнал можно воспроизвести.
func (s Session) Valid() bool { return s.Err == nil }

// Created — время создания сессии: из шапки, а если её нет — по mtime файла.
func (s Session) Created() time.Time {
	if !s.Header.CreatedAt.IsZero() {
		return s.Header.CreatedAt
	}
	return s.ModTime
}

// Sessions перечисляет журналы каталога, самые свежие первыми.
//
// Каждый файл читается и проверяется целиком: продолжать сессию, целостность
// которой не доказана, нельзя. Поэтому битые журналы попадают в список с
// заполненным Err и показываются отдельно (и Latest их пропускает).
func Sessions(dir string) ([]Session, error) {
	if dir == "" {
		dir = DefaultDir
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%s: каталог сессий не найден (сессий ещё не было)", dir)
		}
		return nil, fmt.Errorf("сессии: %w", err)
	}

	out := make([]Session, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".jsonl" {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		info, err := entry.Info()
		if err != nil {
			continue // файл исчез между ReadDir и Info — не наша проблема
		}
		sess := Session{Path: path, ModTime: info.ModTime()}
		rec, err := Read(path)
		if err != nil {
			sess.Err = err
		} else {
			sess.Header = rec.Header
			sess.TxCount = len(rec.Transactions)
		}
		out = append(out, sess)
	}

	sort.SliceStable(out, func(i, j int) bool {
		if vi, vj := out[i].Valid(), out[j].Valid(); vi != vj {
			return vi // читаемые сессии всегда выше битых
		}
		return out[i].Created().After(out[j].Created())
	})
	return out, nil
}

// Latest — самая свежая сессия каталога, которую можно продолжить.
func Latest(dir string) (Session, error) {
	sessions, err := Sessions(dir)
	if err != nil {
		return Session{}, err
	}
	for _, sess := range sessions {
		if sess.Valid() {
			return sess, nil
		}
	}
	if len(sessions) == 0 {
		return Session{}, fmt.Errorf("%s: журналов сессий нет", dir)
	}
	return Session{}, fmt.Errorf("%s: все журналы повреждены (последний: %v)", dir, sessions[0].Err)
}
