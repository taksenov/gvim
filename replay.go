package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"gvim/internal/engine"
	"gvim/internal/journal"
)

// runReplay — подкоманды replay/verify: восстановить сессию из журнала
// и (для verify) убедиться, что хеши состояния сходятся.
func runReplay(args []string, verify bool) error {
	fs := flag.NewFlagSet("replay", flag.ContinueOnError)
	quiet := fs.Bool("q", false, "не печатать транзакции, только итог")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("укажите путь к журналу: gvim replay|verify <journal.jsonl>")
	}
	path := fs.Arg(0)

	var (
		res *journal.Result
		err error
	)
	if verify {
		res, err = journal.Verify(path)
	} else {
		res, err = journal.Replay(path)
	}
	if err != nil {
		return err
	}

	if !*quiet {
		printHeader(res.Header)
		for _, tx := range res.Transactions {
			fmt.Println(formatTransaction(tx))
		}
	}
	printFinal(res)

	if verify {
		fmt.Printf("проверка пройдена: состояние воспроизведено точно (%s)\n",
			engine.ShortHash(res.State.Hash()))
	}
	return nil
}

func printHeader(hdr journal.Header) {
	fmt.Printf("журнал: %s, сид %d, создан %s\n",
		hdr.App, hdr.Seed, hdr.CreatedAt.Local().Format("2006-01-02 15:04:05"))
	fmt.Printf("правила: шагов %d, отдых +%d (caps=%t), шаг %d, диагональ %d, обзор %d км, %s (%s)\n",
		hdr.Rules.MaxSteps, hdr.Rules.RestRestore, hdr.Rules.RestCaps,
		hdr.Rules.OrthogonalCost, hdr.Rules.DiagonalCost, hdr.Rules.SightRadius,
		hdr.Rules.Version, engine.ShortHash(hdr.RulesHash))
	fmt.Printf("старт: клетка %s, хеш %s\n\n", hdr.Start, engine.ShortHash(hdr.StartHash))
}

// formatTransaction печатает одну транзакцию компактной строкой.
func formatTransaction(tx engine.Transaction) string {
	var b strings.Builder
	fmt.Fprintf(&b, "#%-4d ход %-4d %-11s %-6s", tx.Seq, tx.Turn, tx.Kind+dirSuffix(tx.Dir), tx.Result)
	if tx.Result == engine.ResultReject {
		fmt.Fprintf(&b, " %s", tx.Reason)
	} else {
		fmt.Fprintf(&b, " %s → %s  шаги %d", tx.From, tx.To, tx.Steps)
		if tx.Discovered > 0 {
			fmt.Fprintf(&b, "  +%d клеток", tx.Discovered)
		}
	}
	fmt.Fprintf(&b, "  hash %s", engine.ShortHash(tx.StateHash))
	return b.String()
}

func dirSuffix(dir string) string {
	if dir == "" {
		return ""
	}
	return ":" + dir
}

func printFinal(res *journal.Result) {
	st := res.State
	fmt.Fprintf(os.Stdout, "\nитог: клетка %s, ход %d, шагов %d, перемещений %d, отдыхов %d, открыто клеток %d, статус %s\n",
		st.Player, st.Turn, st.Steps, st.Moves, st.Rests, st.ExploredCount(), st.Status)
	fmt.Printf("транзакций %d (commit %d, reject %d), хеш состояния %s\n",
		len(res.Transactions), res.Commits, res.Rejects, engine.ShortHash(st.Hash()))
}
