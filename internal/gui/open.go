package gui

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
)

// openBrowser открывает адрес в отдельном окне.
//
// Приоритет — режим --app у Chromium-браузеров: окно без адресной строки
// и вкладок выглядит как обычное приложение и не мешает игре. Если такого
// браузера нет, используется системный (macOS: open, linux: xdg-open) —
// тогда игра откроется в новом окне или вкладке браузера по умолчанию.
func openBrowser(url string) error {
	if cmd, ok := appModeCommand(url); ok {
		if err := cmd.Start(); err == nil {
			return nil
		}
	}

	var name string
	var args []string
	switch runtime.GOOS {
	case "darwin":
		name, args = "open", []string{url}
	case "windows":
		name, args = "rundll32", []string{"url.dll,FileProtocolHandler", url}
	default:
		name, args = "xdg-open", []string{url}
	}
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("не удалось запустить %s: %w", name, err)
	}
	return nil
}

// appModeCommand ищет Chromium-браузер, умеющий открыть окно в режиме --app.
func appModeCommand(url string) (*exec.Cmd, bool) {
	for _, path := range appModeCandidates() {
		if _, err := os.Stat(path); err != nil {
			continue
		}
		return exec.Command(path, "--app="+url), true
	}
	return nil, false
}

// appModeCandidates перечисляет браузеры, поддерживающие --app.
func appModeCandidates() []string {
	if runtime.GOOS == "darwin" {
		return []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
		}
	}
	names := []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge"}
	out := make([]string, 0, len(names))
	for _, name := range names {
		if path, err := exec.LookPath(name); err == nil {
			out = append(out, path)
		}
	}
	return out
}
