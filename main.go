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
	"gvim/internal/gui"
	"gvim/internal/journal"
	"gvim/internal/tui"
)

const appName = "gvim"

func main() {
	if err := run(os.Args[1:]); err != nil {
		// -h/--help у подкоманды: справка уже напечатана, это не ошибка.
		if errors.Is(err, flag.ErrHelp) {
			return
		}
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
	case "gui":
		return runGUI(args[1:])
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
	fmt.Fprintf(os.Stderr, `%s — пошаговая игра в терминале и в отдельном окне (клетка мира = 1 км²)

Использование:
  %s run [флаги]           новая сессия в терминале
  %s gui [флаги]           новая сессия в отдельном окне (GUI)
  %s resume [журнал]       продолжить сессию (без аргумента — последнюю);
                           -gui — продолжить в окне вместо терминала
  %s sessions [флаги]      список сессий
  %s replay <журнал>       проиграть журнал транзакций
  %s verify <журнал>       проиграть журнал и проверить хеши

Управление (одинаково в терминале и в GUI):
  q w e     шаг ↖ ↑ ↗        a  d     шаг ← →
  z x       шаг ↙ ↘          s        шаг ↓
  r         отдых (восстановить шаги)
  Esc       выход

Флаги run и gui:
`, appName, appName, appName, appName, appName, appName, appName)
	fs, _ := newGUIFlags()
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

	eng, writer, err := newSession(vals)
	if err != nil {
		return err
	}
	defer writer.Close()

	if err := tui.Run(eng, writer.Path(), ""); err != nil {
		return err
	}
	printSummary(eng, writer.Path(), writer.Count())
	return nil
}

// guiFlagValues — флаги подкоманды gui: флаги сессии плюс параметры окна.
type guiFlagValues struct {
	*runFlagValues
	addr   string
	noOpen bool
}

// newGUIFlags объявляет флаги GUI: те же, что у run, и два своих.
func newGUIFlags() (*flag.FlagSet, *guiFlagValues) {
	v := &guiFlagValues{}
	fs, run := newRunFlags()
	v.runFlagValues = run
	fs.Init("gui", flag.ContinueOnError)
	fs.StringVar(&v.addr, "addr", "127.0.0.1:0", "адрес локального сервера GUI; 0 — свободный порт")
	fs.BoolVar(&v.noOpen, "no-open", false, "не открывать окно браузера автоматически")
	return fs, v
}

// runGUI — та же игра, но во втором фронтенде: локальный сервер плюс
// окно браузера вместо POSIX-терминала. Движок, правила и журнал общие,
// поэтому сессию из GUI можно продолжить в терминале и наоборот.
func runGUI(args []string) error {
	fs, vals := newGUIFlags()
	if err := fs.Parse(args); err != nil {
		return err
	}

	eng, writer, err := newSession(vals.runFlagValues)
	if err != nil {
		return err
	}
	defer writer.Close()

	if err := gui.Serve(gui.Options{
		Engine:      eng,
		JournalPath: writer.Path(),
		Addr:        vals.addr,
		OpenBrowser: !vals.noOpen,
	}); err != nil {
		return err
	}
	printSummary(eng, writer.Path(), writer.Count())
	return nil
}

// newSession создаёт движок и журнал новой сессии — общая часть run и gui.
func newSession(vals *runFlagValues) (*engine.Engine, *journal.Writer, error) {
	rules := vals.rules()
	if err := rules.Validate(); err != nil {
		return nil, nil, err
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
		return nil, nil, err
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
		return nil, nil, err
	}
	eng.AttachSink(writer)
	return eng, writer, nil
}

// printSummary печатает итог сессии — общий для run, gui и resume.
func printSummary(eng *engine.Engine, path string, txCount int) {
	st := eng.State()
	fmt.Printf("\nсессия: %s\n", path)
	fmt.Printf("клетка %s, ход %d, шагов %d/%d, открыто клеток %d\n",
		st.Player, st.Turn, st.Steps, eng.Rules().MaxSteps, st.ExploredCount())
	fmt.Printf("транзакций: %d, финальный хеш состояния: %s\n", txCount, engine.ShortHash(st.Hash()))
	fmt.Printf("проверить журнал:   %s verify %s\n", appName, path)
	fmt.Printf("вернуться в сессию: %s resume %s\n", appName, path)
}
