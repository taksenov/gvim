package gui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"gvim/internal/engine"
)

// Options — параметры запуска GUI-режима.
type Options struct {
	Engine      *engine.Engine
	JournalPath string
	Message     string // строка под картой до первой команды
	Addr        string // адрес локального сервера; пусто — 127.0.0.1:0 (любой порт)
	OpenBrowser bool   // открыть окно автоматически
	Out         io.Writer
}

// Serve поднимает локальный сервер, открывает окно и блокируется, пока
// игрок не выйдет (Esc или кнопка «выход») либо не нажмёт Ctrl-C
// в терминале, откуда игра запущена.
//
// Слушается только 127.0.0.1: игра не должна быть доступна по сети.
func Serve(opts Options) error {
	if opts.Engine == nil {
		return errors.New("gui: нужен движок")
	}
	addr := opts.Addr
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}

	srv := NewServer(opts.Engine, opts.JournalPath, opts.Message)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("gui: не удалось занять %s: %w", addr, err)
	}
	defer ln.Close()

	url := "http://" + ln.Addr().String() + "/"
	fmt.Fprintf(out, "gui: %s\n", url)
	if opts.OpenBrowser {
		if err := openBrowser(url); err != nil {
			fmt.Fprintf(out, "gui: откройте окно вручную: %v\n", err)
		}
	}

	httpSrv := &http.Server{Handler: srv.Handler()}
	serveErr := make(chan error, 1)
	go func() { serveErr <- httpSrv.Serve(ln) }()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)

	select {
	case <-srv.Done():
	case got := <-sig:
		fmt.Fprintf(out, "\ngui: прерывание (%v)\n", got)
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
	return nil
}
