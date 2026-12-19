package journal

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"gvim/internal/engine"
)

// FormatVersion — версия формата журнала. Меняется, если меняется
// структура записей; replay обязан отказаться читать незнакомый формат.
const FormatVersion = 1

const headerType = "header"

// Header — первая строка журнала: всё, что нужно, чтобы воспроизвести
// сессию с нуля. Состояния здесь нет — только сид, правила и стартовый хеш.
type Header struct {
	Type      string       `json:"type"`
	Format    int          `json:"format"`
	App       string       `json:"app"`
	Seed      int64        `json:"seed"`
	Rules     engine.Rules `json:"rules"`
	RulesHash string       `json:"rules_hash"`
	Start     engine.Vec2  `json:"start"`
	StartHash string       `json:"start_state_hash"`
	CreatedAt time.Time    `json:"created_at"`
}

// Writer — журнал транзакций в режиме append-only (WAL).
//
// Каждая запись сбрасывается на диск сразу: если игру убить SIGKILL,
// журнал останется валидным до последней команды.
type Writer struct {
	f        *os.File
	enc      *json.Encoder
	path     string
	header   Header
	count    int
	repaired int64 // сколько байт оборванного хвоста отрезано при Open
}

// Create создаёт (перезаписывает) журнал и пишет шапку.
func Create(path string, hdr Header) (*Writer, error) {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("журнал: %w", err)
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, fmt.Errorf("журнал: %w", err)
	}

	hdr.Type = headerType
	if hdr.Format == 0 {
		hdr.Format = FormatVersion
	}

	w := &Writer{f: f, enc: json.NewEncoder(f), path: path, header: hdr}
	if err := w.enc.Encode(hdr); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("журнал: шапка: %w", err)
	}
	return w, nil
}

// Path — путь к файлу журнала.
func (w *Writer) Path() string { return w.path }

// Open открывает существующий журнал на дозапись — так сессия продолжается
// после выхода из игры.
//
// Журнал проверяется целиком (шапка, seq, цепочка хешей): дозаписывать в
// испорченный файл нельзя, иначе продолжение сессии станет недоказуемым.
// Исключение — оборванный хвост: если процесс убили посреди записи, последняя
// недописанная строка отрезается (см. Repaired), а всё до неё остаётся.
func Open(path string) (*Writer, error) {
	repaired, err := trimTornTail(path)
	if err != nil {
		return nil, err
	}
	rec, err := Read(path)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("журнал: %w", err)
	}
	return &Writer{
		f:        f,
		enc:      json.NewEncoder(f),
		path:     path,
		header:   rec.Header,
		count:    len(rec.Transactions),
		repaired: repaired,
	}, nil
}

// Repaired — сколько байт оборванной последней записи пришлось отрезать
// при открытии (0 — журнал был целым).
func (w *Writer) Repaired() int64 { return w.repaired }

// trimTornTail отрезает недописанную последнюю строку файла.
//
// WAL пишет запись одной строкой и сразу Sync: единственное, что может
// остаться после аварии, — хвост последней строки без завершающего '\n'.
// Всё, что до него, валидно, поэтому хвост отрезается, а не чинится.
func trimTornTail(path string) (int64, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0o644)
	if err != nil {
		return 0, fmt.Errorf("журнал: %w", err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return 0, fmt.Errorf("журнал: %w", err)
	}
	size := info.Size()
	if size == 0 {
		return 0, nil
	}

	last := make([]byte, 1)
	if _, err := f.ReadAt(last, size-1); err != nil {
		return 0, fmt.Errorf("журнал: %w", err)
	}
	if last[0] == '\n' {
		return 0, nil
	}

	const chunk = 64 << 10
	buf := make([]byte, chunk)
	for end := size; end > 0; {
		start := end - chunk
		if start < 0 {
			start = 0
		}
		n := int(end - start)
		if _, err := f.ReadAt(buf[:n], start); err != nil && !errors.Is(err, io.EOF) {
			return 0, fmt.Errorf("журнал: %w", err)
		}
		if idx := bytes.LastIndexByte(buf[:n], '\n'); idx >= 0 {
			keep := start + int64(idx) + 1
			if err := f.Truncate(keep); err != nil {
				return 0, fmt.Errorf("журнал: %w", err)
			}
			return size - keep, nil
		}
		end = start
	}

	// Ни одного перевода строки — в файле нет ни одной целой записи.
	if err := f.Truncate(0); err != nil {
		return 0, fmt.Errorf("журнал: %w", err)
	}
	return size, nil
}

// Header — шапка, с которой создан журнал.
func (w *Writer) Header() Header { return w.header }

// Count — сколько транзакций записано.
func (w *Writer) Count() int { return w.count }

// AppendTx реализует engine.Sink.
func (w *Writer) AppendTx(tx engine.Transaction) error {
	if w.f == nil {
		return errors.New("журнал: запись в закрытый файл")
	}
	if err := w.enc.Encode(tx); err != nil {
		return fmt.Errorf("журнал: транзакция #%d: %w", tx.Seq, err)
	}
	w.count++
	if err := w.f.Sync(); err != nil {
		return fmt.Errorf("журнал: sync: %w", err)
	}
	return nil
}

// Close закрывает файл (повторный вызов безопасен).
func (w *Writer) Close() error {
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}

// Record — прочитанный журнал целиком.
type Record struct {
	Path         string
	Header       Header
	Transactions []engine.Transaction
}

// Read разбирает журнал и проверяет его целостность:
//   - формат и шапка на месте;
//   - seq идут подряд;
//   - цепочка prev_hash/state_hash не разорвана.
func Read(path string) (*Record, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("журнал: %w", err)
	}
	defer f.Close()

	br := bufio.NewReaderSize(f, 1<<20)
	rec := &Record{Path: path}
	lineNo := 0

	for {
		line, readErr := br.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			lineNo++
			if lineNo == 1 {
				if err := json.Unmarshal(trimmed, &rec.Header); err != nil {
					return nil, fmt.Errorf("%s:1: шапка журнала: %w", path, err)
				}
				if rec.Header.Type != headerType {
					return nil, fmt.Errorf("%s:1: это не журнал gvim (type=%q)", path, rec.Header.Type)
				}
				if rec.Header.Format != FormatVersion {
					return nil, fmt.Errorf("%s:1: формат журнала %d не поддерживается (ожидается %d)",
						path, rec.Header.Format, FormatVersion)
				}
			} else {
				var tx engine.Transaction
				if err := json.Unmarshal(trimmed, &tx); err != nil {
					return nil, fmt.Errorf("%s:%d: запись повреждена или оборвана: %w", path, lineNo, err)
				}
				rec.Transactions = append(rec.Transactions, tx)
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return nil, fmt.Errorf("журнал: %w", readErr)
		}
	}

	if lineNo == 0 {
		return nil, fmt.Errorf("%s: пустой журнал", path)
	}

	prev := rec.Header.StartHash
	for i, tx := range rec.Transactions {
		if tx.Seq != uint64(i+1) {
			return nil, fmt.Errorf("%s: транзакция #%d: ожидался seq=%d, получен %d", path, i+1, i+1, tx.Seq)
		}
		if tx.PrevHash != prev {
			return nil, fmt.Errorf("%s: транзакция #%d: разорвана цепочка хешей", path, i+1)
		}
		prev = tx.StateHash
	}
	return rec, nil
}
