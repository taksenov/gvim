// gvim — терминальная пошаговая игра с процедурным миром,
// клетка которого равна одному квадратному километру.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"gvim/internal/engine"
	"gvim/internal/journal"
	"gvim/internal/tui"
)

const appName = "gvim"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", appName, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		usage()
		return errors.New("не указана подкоманда")
	}
	switch args[0] {
	case "run":
		return runGame(args[1:])
	case "resume":
		return runResume(args[1:])
	case "sessions":
		return runSessions(args[1:])
	case "replay":
		return runReplay(args[1:], false)
	case "verify":
		return runReplay(args[1:], true)
	case "help", "-h", "--help":
		usage()
		return nil
	default:
		usage()
		return fmt.Errorf("неизвестная подкоманда %q", args[0])
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `%s — пошаговая игра в терминале (клетка мира = 1 км²)

Использование:
  %s run [флаги]           новая сессия
  %s resume [журнал]       продолжить сессию (без аргумента — последнюю)
  %s sessions [флаги]      список сессий
  %s replay <журнал>       проиграть журнал транзакций
  %s verify <журнал>       проиграть журнал и проверить хеши

Управление:
  q w e     шаг ↖ ↑ ↗        a  d     шаг ← →
  z x       шаг ↙ ↘          s        шаг ↓
  r         отдых (восстановить шаги)
  Esc       выход

Флаги run:
`, appName, appName, appName, appName, appName, appName)
	fs, _ := newRunFlags()
	fs.SetOutput(os.Stderr)
	fs.PrintDefaults()
}

// runFlagValues — значения флагов подкоманды run.
type runFlagValues struct {
	seed        int64
	journalPath string
	maxSteps    int
	rest        int
	sight       int
	diag        int
	ortho       int
	caps        bool
}

// newRunFlags объявляет флаги в одном месте: их же печатает usage(),
// поэтому справка и парсер не могут разойтись.
func newRunFlags() (*flag.FlagSet, *runFlagValues) {
	v := &runFlagValues{}
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.Int64Var(&v.seed, "seed", 0, "сид мира; 0 — взять случайный")
	fs.StringVar(&v.journalPath, "journal", "", "путь журнала транзакций (по умолчанию sessions/gvim-<сид>-<время>.jsonl)")
	fs.IntVar(&v.maxSteps, "max-steps", engine.DefaultRules.MaxSteps, "лимит шагов")
	fs.IntVar(&v.rest, "rest", engine.DefaultRules.RestRestore, "сколько шагов восстанавливает отдых")
	fs.IntVar(&v.sight, "sight", engine.DefaultRules.SightRadius, "радиус обзора, км")
	fs.IntVar(&v.diag, "diag", engine.DefaultRules.DiagonalCost, "стоимость диагонального шага")
	fs.IntVar(&v.ortho, "ortho", engine.DefaultRules.OrthogonalCost, "стоимость шага по вертикали/горизонтали")
	fs.BoolVar(&v.caps, "caps", engine.DefaultRules.RestCaps, "не поднимать шаги выше лимита при отдыхе")
	return fs, v
}

// rules собирает правила баланса из значений флагов.
func (v *runFlagValues) rules() engine.Rules {
	rules := engine.DefaultRules
	rules.MaxSteps = v.maxSteps
	rules.RestRestore = v.rest
	rules.SightRadius = v.sight
	rules.DiagonalCost = v.diag
	rules.OrthogonalCost = v.ortho
	rules.RestCaps = v.caps
	return rules
}

func runGame(args []string) error {
	fs, vals := newRunFlags()
	if err := fs.Parse(args); err != nil {
		return err
	}

	rules := vals.rules()
	if err := rules.Validate(); err != nil {
		return err
	}

	seed := vals.seed
	if seed == 0 {
		seed = time.Now().UnixNano()
	}

	path := vals.journalPath
	if path == "" {
		name := fmt.Sprintf("gvim-%d-%s.jsonl", seed, time.Now().Format("20060102-150405"))
		path = filepath.Join(journal.DefaultDir, name)
	}

	eng, err := engine.New(engine.Config{Rules: rules, Seed: seed})
	if err != nil {
		return err
	}

	writer, err := journal.Create(path, journal.Header{
		App:       appName,
		Seed:      seed,
		Rules:     rules,
		RulesHash: rules.Hash(),
		Start:     eng.State().Player,
		StartHash: eng.StartHash(),
		CreatedAt: time.Now().UTC(),
	})
	if err != nil {
		return err
	}
	defer writer.Close()
	eng.AttachSink(writer)

	if err := tui.Run(eng, writer.Path(), ""); err != nil {
		return err
	}
	printSummary(eng, writer.Path(), writer.Count())
	return nil
}

// printSummary печатает итог сессии — общий для run и resume.
func printSummary(eng *engine.Engine, path string, txCount int) {
	st := eng.State()
	fmt.Printf("\nсессия: %s\n", path)
	fmt.Printf("клетка %s, ход %d, шагов %d/%d, открыто клеток %d\n",
		st.Player, st.Turn, st.Steps, eng.Rules().MaxSteps, st.ExploredCount())
	fmt.Printf("транзакций: %d, финальный хеш состояния: %s\n", txCount, engine.ShortHash(st.Hash()))
	fmt.Printf("проверить журнал:   %s verify %s\n", appName, path)
	fmt.Printf("вернуться в сессию: %s resume %s\n", appName, path)
}
