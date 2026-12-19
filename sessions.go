package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"gvim/internal/engine"
	"gvim/internal/gui"
	"gvim/internal/journal"
	"gvim/internal/tui"
)

// runResume — возврат в сессию: восстановить состояние из журнала и
// продолжить писать в тот же файл. Без аргумента берётся последняя сессия.
// Флаг -gui продолжает её в окне (GUI) вместо терминала.
func runResume(args []string) error {
	fs := flag.NewFlagSet("resume", flag.ContinueOnError)
	dir := fs.String("dir", journal.DefaultDir, "каталог журналов для поиска последней сессии")
	useGUI := fs.Bool("gui", false, "продолжить в отдельном окне (GUI) вместо терминала")
	addr := fs.String("addr", "127.0.0.1:0", "адрес локального сервера GUI; 0 — свободный порт")
	noOpen := fs.Bool("no-open", false, "не открывать окно браузера автоматически")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 1 {
		return errors.New("укажите не больше одного журнала: gvim resume [journal.jsonl]")
	}

	path := fs.Arg(0)
	if path == "" {
		sess, err := journal.Latest(*dir)
		if err != nil {
			return err
		}
		path = sess.Path
	}

	res, err := journal.Resume(path)
	if err != nil {
		return err
	}
	defer res.Close()

	if repaired := res.Writer.Repaired(); repaired > 0 {
		fmt.Printf("журнал починен: отрезано %d байт недописанной записи (%s)\n", repaired, path)
	}
	if st := res.State; st.Status != engine.StatusPlaying {
		return fmt.Errorf("%s: сессия уже завершена (статус %s), продолжать нечего", path, st.Status)
	}

	fmt.Printf("возврат в сессию: %s\n", path)
	fmt.Printf("сид %d, клетка %s, ход %d, шагов %d/%d, транзакций %d\n",
		res.Header.Seed, res.State.Player, res.State.Turn, res.State.Steps,
		res.Header.Rules.MaxSteps, len(res.Transactions))

	if *useGUI {
		if err := gui.Serve(gui.Options{
			Engine:      res.Engine,
			JournalPath: res.Writer.Path(),
			Message:     res.ContinueMessage(),
			Addr:        *addr,
			OpenBrowser: !*noOpen,
		}); err != nil {
			return err
		}
	} else if err := tui.Run(res.Engine, res.Writer.Path(), res.ContinueMessage()); err != nil {
		return err
	}
	printSummary(res.Engine, res.Writer.Path(), res.Writer.Count())
	return nil
}

// runSessions — список журналов: чтобы выбрать, в какую сессию возвращаться.
func runSessions(args []string) error {
	fs := flag.NewFlagSet("sessions", flag.ContinueOnError)
	dir := fs.String("dir", journal.DefaultDir, "каталог журналов")
	if err := fs.Parse(args); err != nil {
		return err
	}

	sessions, err := journal.Sessions(*dir)
	if err != nil {
		return err
	}
	if len(sessions) == 0 {
		fmt.Printf("%s: журналов сессий нет\n", *dir)
		return nil
	}

	latest := ""
	for _, sess := range sessions {
		if sess.Valid() {
			latest = sess.Path
			break
		}
	}
	for _, sess := range sessions {
		mark := " "
		if sess.Path == latest {
			mark = "*"
		}
		fmt.Printf("%s %s  ", mark, sess.Created().Local().Format("2006-01-02 15:04"))
		if !sess.Valid() {
			fmt.Printf("повреждён: %v\n", sess.Err) // в тексте ошибки путь уже есть
			continue
		}
		fmt.Printf("сид %-20d транзакций %-6d %s\n", sess.Header.Seed, sess.TxCount, sess.Path)
	}
	fmt.Fprintf(os.Stderr, "\n* — последняя сессия; продолжить: %s resume (или %s resume <журнал>)\n", appName, appName)
	return nil
}
