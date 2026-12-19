package gui

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gvim/internal/engine"
	"gvim/internal/journal"
)

// newTestServer поднимает сервер поверх настоящего журнала в t.TempDir():
// тест проверяет тем самым, что GUI пишет сессию тем же путём, что и TUI.
func newTestServer(t *testing.T) (*Server, *journal.Writer) {
	t.Helper()
	eng := newTestEngine(t)
	rules := eng.Rules()
	writer, err := journal.Create(filepath.Join(t.TempDir(), "gui.jsonl"), journal.Header{
		App:       "gvim",
		Seed:      eng.Seed(),
		Rules:     rules,
		RulesHash: rules.Hash(),
		Start:     eng.State().Player,
		StartHash: eng.StartHash(),
		CreatedAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("журнал: %v", err)
	}
	t.Cleanup(func() { _ = writer.Close() })
	eng.AttachSink(writer)
	return NewServer(eng, writer.Path(), "стартовое сообщение"), writer
}

func TestServerServesAssets(t *testing.T) {
	srv, _ := newTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	cases := []struct {
		path string
		want string
	}{
		{"/", "<canvas"},
		{"/app.js", "/api/command"},
		{"/style.css", "#map"},
	}
	for _, c := range cases {
		res, err := ts.Client().Get(ts.URL + c.path)
		if err != nil {
			t.Fatalf("%s: %v", c.path, err)
		}
		body, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if err != nil {
			t.Fatalf("%s: чтение ответа: %v", c.path, err)
		}
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s: статус %d", c.path, res.StatusCode)
		}
		if !strings.Contains(string(body), c.want) {
			t.Fatalf("%s: в ответе нет %q", c.path, c.want)
		}
	}
}

func TestServerStateSnapshot(t *testing.T) {
	srv, writer := newTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	res, err := ts.Client().Get(ts.URL + "/api/state?cols=31&rows=11")
	if err != nil {
		t.Fatalf("запрос: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("статус %d", res.StatusCode)
	}

	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("чтение ответа: %v", err)
	}

	var snap Snapshot
	if err := json.Unmarshal(body, &snap); err != nil {
		t.Fatalf("разбор снимка: %v", err)
	}
	// Клетки должны быть массивом чисел: []byte encoding/json пишет в base64,
	// и тогда клиент получил бы строку вместо массива.
	var raw struct {
		Cells json.RawMessage `json:"cells"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatalf("разбор сырого снимка: %v", err)
	}
	if !strings.HasPrefix(string(raw.Cells), "[") {
		t.Fatalf("cells не массив чисел: %.20s", raw.Cells)
	}
	if snap.Cols != 31 || snap.Rows != 11 {
		t.Fatalf("окно %dx%d, ожидалось 31x11", snap.Cols, snap.Rows)
	}
	if len(snap.Cells) != 31*11 {
		t.Fatalf("клеток %d, ожидалось %d", len(snap.Cells), 31*11)
	}
	if snap.Journal != writer.Path() {
		t.Fatalf("журнал %q, ожидался %q", snap.Journal, writer.Path())
	}
	if snap.Message != "стартовое сообщение" {
		t.Fatalf("сообщение %q", snap.Message)
	}
	if snap.Steps != snap.MaxSteps {
		t.Fatalf("шагов %d из %d в начале сессии", snap.Steps, snap.MaxSteps)
	}
}

// postCommand отправляет команду так же, как это делает app.js.
func postCommand(t *testing.T, ts *httptest.Server, body string) (*http.Response, Snapshot) {
	t.Helper()
	res, err := ts.Client().Post(ts.URL+"/api/command?cols=21&rows=11", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("запрос: %v", err)
	}
	defer res.Body.Close()
	var snap Snapshot
	if res.StatusCode == http.StatusOK {
		if err := json.NewDecoder(res.Body).Decode(&snap); err != nil {
			t.Fatalf("разбор снимка: %v", err)
		}
	}
	return res, snap
}

func TestServerCommandWritesJournal(t *testing.T) {
	srv, writer := newTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	start := srv.snapshot(View{Cols: 21, Rows: 11}).Player

	// Ищем направление, в котором шаг удаётся: отказ — тоже транзакция,
	// но проверить хочется именно продолжение сессии.
	var snap Snapshot
	moved := false
	for _, dir := range engine.AllDirections() {
		res, got := postCommand(t, ts, `{"kind":"move","dir":"`+dir.String()+`"}`)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("шаг %s: статус %d", dir, res.StatusCode)
		}
		snap = got
		if snap.Player != start {
			moved = true
			break
		}
	}
	if !moved {
		t.Fatal("игрок не сдвинулся ни в одном направлении")
	}

	if snap.Turn == 0 {
		t.Fatal("ход не увеличился после успешного шага")
	}
	if snap.Sequence != uint64(writer.Count()) {
		t.Fatalf("снимок сообщает %d транзакций, в журнале %d", snap.Sequence, writer.Count())
	}
	if snap.Sequence == 0 {
		t.Fatal("команда не попала в журнал")
	}
	if snap.Message == "" {
		t.Fatal("сообщение под картой пустое")
	}
}

func TestServerCommandRejectsBadRequest(t *testing.T) {
	srv, writer := newTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	cases := []string{
		`{"kind":"teleport"}`,
		`{"kind":"move","dir":"sideways"}`,
		`{"kind":"move"}`,
		`не json`,
	}
	for _, body := range cases {
		res, _ := postCommand(t, ts, body)
		if res.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s: статус %d, ожидался 400", body, res.StatusCode)
		}
	}
	if writer.Count() != 0 {
		t.Fatalf("некорректные команды записались в журнал: %d", writer.Count())
	}

	res, err := ts.Client().Get(ts.URL + "/api/command")
	if err != nil {
		t.Fatalf("запрос: %v", err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/command: статус %d, ожидался 405", res.StatusCode)
	}
}

func TestServerRestCommand(t *testing.T) {
	srv, writer := newTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// В начале сессии шаги полны, поэтому отдых отклоняется — но это
	// штатный игровой отказ (200 + сообщение), а не ошибка клиента.
	res, snap := postCommand(t, ts, `{"kind":"rest"}`)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("статус %d", res.StatusCode)
	}
	if snap.Message == "" {
		t.Fatal("отказ без сообщения")
	}
	if writer.Count() != 1 {
		t.Fatalf("в журнале %d транзакций, ожидалась 1", writer.Count())
	}
	if snap.Turn != 0 {
		t.Fatalf("отклонённый отдых сдвинул ход: %d", snap.Turn)
	}
}

func TestServerEventsAndQuit(t *testing.T) {
	srv, _ := newTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	res, err := ts.Client().Get(ts.URL + "/api/events")
	if err != nil {
		t.Fatalf("поток событий: %v", err)
	}
	defer res.Body.Close()
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("Content-Type %q", ct)
	}

	lines := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()

	waitFor := func(want string) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case line, ok := <-lines:
				if !ok {
					t.Fatalf("поток закрылся до %q", want)
				}
				if strings.Contains(line, want) {
					return
				}
			case <-deadline:
				t.Fatalf("не дождались %q в потоке событий", want)
			}
		}
	}

	waitFor("event: ready")

	res, snap := postCommand(t, ts, `{"kind":"rest"}`)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("статус %d", res.StatusCode)
	}
	if snap.Turn != 0 {
		t.Fatalf("отдых сдвинул ход: %d", snap.Turn)
	}
	waitFor("event: tick")

	qres, err := ts.Client().Post(ts.URL+"/api/quit", "application/json", nil)
	if err != nil {
		t.Fatalf("выход: %v", err)
	}
	_ = qres.Body.Close()
	if qres.StatusCode != http.StatusNoContent {
		t.Fatalf("статус выхода %d", qres.StatusCode)
	}

	select {
	case <-srv.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("сервер не завершился после /api/quit")
	}
}
