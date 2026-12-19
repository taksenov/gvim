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
	f      *os.File
	enc    *json.Encoder
	path   string
	header Header
	count  int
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
