package gui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"gvim/internal/engine"
)

// Server отдаёт клиенту снимки состояния и принимает команды игрока.
//
// Движок не потокобезопасен, поэтому ВСЁ обращение к нему идёт под одним
// мьютексом: команда (Apply), снимок (Engine) и рассылка «что-то
// изменилось». Клиентов может быть несколько (несколько окон) — все видят
// одну и ту же игру, а SSE сообщает им, когда перечитать состояние.
type Server struct {
	eng         *engine.Engine
	journalPath string
	message     string

	mu   sync.Mutex
	subs map[chan struct{}]struct{}

	done      chan struct{}
	closeOnce sync.Once
}

// NewServer создаёт сервер поверх готового движка. message — стартовая
// строка под картой (для continue-сессии — «продолжение сессии…»).
func NewServer(eng *engine.Engine, journalPath, message string) *Server {
	return &Server{
		eng:         eng,
		journalPath: journalPath,
		message:     message,
		subs:        make(map[chan struct{}]struct{}),
		done:        make(chan struct{}),
	}
}

// Done закрывается, когда сервер должен завершиться (кнопка «Выход»).
func (s *Server) Done() <-chan struct{} { return s.done }

// Quit просит сервер завершиться; повторный вызов безопасен.
func (s *Server) Quit() {
	s.closeOnce.Do(func() {
		close(s.done)
		s.mu.Lock()
		for ch := range s.subs {
			close(ch)
		}
		s.subs = nil
		s.mu.Unlock()
	})
}

// Handler собирает маршруты. Отдельный метод, а не http.DefaultServeMux,
// чтобы сервер можно было поднять в тесте через httptest.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", s.staticHandler("index.html", "text/html; charset=utf-8"))
	mux.Handle("/app.js", s.staticHandler("app.js", "text/javascript; charset=utf-8"))
	mux.Handle("/style.css", s.staticHandler("style.css", "text/css; charset=utf-8"))
	mux.HandleFunc("/api/state", s.handleState)
	mux.HandleFunc("/api/command", s.handleCommand)
	mux.HandleFunc("/api/events", s.handleEvents)
	mux.HandleFunc("/api/quit", s.handleQuit)
	return mux
}

// staticHandler отдаёт встроенный файл: игра остаётся одним бинарником
// без внешних данных рядом с ним.
func (s *Server) staticHandler(name, contentType string) http.Handler {
	data, err := assets.ReadFile("assets/" + name)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err != nil {
			http.Error(w, "gui: встроенные ассеты недоступны: "+err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
	})
}

// handleState отдаёт снимок окна. Размер окна клиент считает сам из пикселей,
// сервер его только зажимает (см. View.Clamp).
func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "только GET", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, s.snapshot(viewFrom(r)))
}

// viewFrom читает размер окна карты из строки запроса.
func viewFrom(r *http.Request) View {
	q := r.URL.Query()
	return View{
		Cols: atoiDefault(q.Get("cols"), 61),
		Rows: atoiDefault(q.Get("rows"), 31),
	}
}

// commandRequest — команда игрока в терминах движка: move с направлением
// или rest. Выход — отдельный POST /api/quit, а не транзакция.
type commandRequest struct {
	Kind string `json:"kind"`
	Dir  string `json:"dir,omitempty"`
}

// handleCommand применяет команду через движок — тем же путём, что и TUI:
// транзакция уходит в журнал, состояние меняется только через Apply.
func (s *Server) handleCommand(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "только POST", http.StatusMethodNotAllowed)
		return
	}

	var req commandRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		http.Error(w, "gui: команда не разобрана: "+err.Error(), http.StatusBadRequest)
		return
	}
	cmd, err := requestCommand(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	events, err := s.apply(cmd)
	if err != nil {
		http.Error(w, "gui: "+err.Error(), http.StatusInternalServerError)
		return
	}

	message := summarize(events)
	s.mu.Lock()
	s.message = message
	s.mu.Unlock()

	writeJSON(w, s.snapshot(viewFrom(r)))
}

// requestCommand переводит JSON-команду в engine.Command.
// Ошибка здесь — ошибка клиента (400), а не игровой отказ.
func requestCommand(req commandRequest) (engine.Command, error) {
	switch engine.CmdKind(req.Kind) {
	case engine.CmdMove:
		dir, ok := engine.ParseDirection(req.Dir)
		if !ok {
			return engine.Command{}, fmt.Errorf("gui: неизвестное направление %q", req.Dir)
		}
		return engine.Move(dir), nil
	case engine.CmdRest:
		return engine.RestCommand(), nil
	}
	return engine.Command{}, fmt.Errorf("gui: неизвестная команда %q", req.Kind)
}

// apply выполняет команду и будит SSE-подписчиков.
func (s *Server) apply(cmd engine.Command) ([]engine.Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	events, err := s.eng.Apply(cmd)
	if err != nil {
		return nil, err
	}
	for ch := range s.subs {
		select {
		case ch <- struct{}{}:
		default: // медленный клиент пропускает сигнал и перечитает состояние позже
		}
	}
	return events, nil
}

// summarize — строка под картой из событий одной команды.
func summarize(events []engine.Event) string {
	parts := make([]string, 0, len(events))
	for _, ev := range events {
		if text := ev.Text(); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "; ")
}

// snapshot собирает снимок состояния под мьютексом.
func (s *Server) snapshot(view View) Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap := BuildSnapshot(s.eng, view)
	snap.Journal = s.journalPath
	snap.Message = s.message
	return snap
}

// handleEvents — SSE-поток «состояние изменилось». Гнать через него сами
// снимки смысла нет: клиентов может быть несколько, а перечитать состояние
// по сигналу дешевле, чем дублировать JSON в каждый поток.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "gui: поток событий не поддерживается", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "keep-alive")

	ch, ok := s.subscribe()
	if !ok {
		return // сервер уже завершается: соединение просто закрывается
	}
	defer s.unsubscribe(ch)

	fmt.Fprint(w, "event: ready\ndata: ok\n\n")
	flusher.Flush()

	for {
		select {
		case _, alive := <-ch:
			if !alive {
				return
			}
			fmt.Fprint(w, "event: tick\ndata: 1\n\n")
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

func (s *Server) subscribe() (chan struct{}, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.subs == nil {
		return nil, false
	}
	ch := make(chan struct{}, 1)
	s.subs[ch] = struct{}{}
	return ch, true
}

func (s *Server) unsubscribe(ch chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.subs == nil {
		return
	}
	delete(s.subs, ch)
}

// handleQuit завершает сервер: окно закрывается, CLI печатает итог сессии.
func (s *Server) handleQuit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "только POST", http.StatusMethodNotAllowed)
		return
	}
	s.Quit()
	w.WriteHeader(http.StatusNoContent)
}

// writeJSON — снимок состояния или снимок после команды.
// HTML не экранируется: клиент рисует canvas и текст вставляет текстовыми узлами.
func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func atoiDefault(s string, def int) int {
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return def
	}
	return n
}
