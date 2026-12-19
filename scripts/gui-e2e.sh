#!/usr/bin/env bash
# E2E-проверка GUI-режима: реальный сервер, HTTP API, журнал, resume.
#
# Окно браузера не нужно: проверяется то, что GUI-фронтенд видит по сети, —
# снимок окна, команды, SSE-сигналы и запись транзакций в журнал. Клиентский
# app.js этим скриптом не покрыт (нужен JS-движок), зато проверяется контракт,
# на который он опирается.
#
# Запуск: scripts/gui-e2e.sh   (нужны go, curl, python3)
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"

go_bin=${GO:-$(command -v go || echo /usr/local/go/bin/go)}
for tool in curl python3; do
  if ! command -v "$tool" > /dev/null; then
    echo "skip: нет $tool — GUI E2E не запускается"
    exit 0
  fi
done

tmp=$(mktemp -d)
srv_pid=""
cleanup() {
  [ -n "$srv_pid" ] && kill "$srv_pid" 2> /dev/null || true
  rm -rf "$tmp"
}
trap cleanup EXIT

echo "=== сборка во временный бинарник ==="
gvim="$tmp/gvim"
"$go_bin" build -o "$gvim" .

# start_gui <лог> <аргументы gvim...> — поднимает сервер; результат в
# srv_pid (pid процесса) и srv_url (адрес). Глобальные переменные, а не
# stdout: сервер должен остаться дочерним процессом этого скрипта, иначе
# его нельзя дождаться через wait.
start_gui() {
  local log=$1
  shift
  "$gvim" "$@" > "$log" 2>&1 &
  srv_pid=$!
  srv_url=""
  for _ in $(seq 1 100); do
    srv_url=$(grep -o 'http://[^ ]*' "$log" | head -1 || true)
    [ -n "$srv_url" ] && return 0
    sleep 0.1
  done
  echo "FAIL: URL не появился в $log" >&2
  cat "$log" >&2
  return 1
}

stop_gui() {
  curl -s -o /dev/null --max-time 5 -X POST "${1}api/quit"
  wait "$srv_pid"
  srv_pid=""
}

journal=$tmp/gui.jsonl

echo "=== новая сессия ==="
start_gui "$tmp/out.log" gui --addr 127.0.0.1:0 --no-open --journal "$journal" --seed 31
url=$srv_url
echo "url: $url"
curl -s --max-time 5 "$url" | grep -q '<canvas' && echo 'index: canvas есть'

curl -s --max-time 5 "${url}api/state?cols=31&rows=11" > "$tmp/state.json"
python3 - "$tmp/state.json" "$journal" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d['cols'] == 31 and d['rows'] == 11, d['cols']
assert len(d['cells']) == 31 * 11, len(d['cells'])
assert d['steps'] == d['max_steps'] == 100, d['steps']
assert d['journal'] == sys.argv[2], d['journal']
assert d['player_at'] == 5 * 31 + 15, d['player_at']
assert d['sequence'] == 0, d['sequence']
print('state ok:', d['player'], d['terrain'], 'клеток', len(d['cells']))
PY

echo "=== команды ==="
for dir in up right down-left left; do
  curl -s --max-time 5 -X POST -H 'Content-Type: application/json' \
    -d "{\"kind\":\"move\",\"dir\":\"$dir\"}" "${url}api/command?cols=31&rows=11" \
    > "$tmp/cmd.json"
  python3 - "$tmp/cmd.json" "$dir" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
print(f"  {sys.argv[2]:9s}: ход {d['turn']}, транзакций {d['sequence']}, {d['message']}")
PY
done

lines_before=$(wc -l < "$journal" | tr -d ' ')
code=$(curl -s --max-time 5 -o "$tmp/bad.txt" -w '%{http_code}' -X POST \
  -H 'Content-Type: application/json' -d '{"kind":"teleport"}' "${url}api/command")
[ "$code" = 400 ] || { echo "FAIL: неизвестная команда дала $code"; exit 1; }
lines_after=$(wc -l < "$journal" | tr -d ' ')
[ "$lines_before" = "$lines_after" ] || { echo "FAIL: ошибка клиента попала в журнал"; exit 1; }
echo "  неизвестная команда: 400, журнал не вырос ($lines_after строк)"

echo -n 'sse: '
# Поток живёт до выхода; обрываем по таймауту, поэтому exit 28 — это норма.
curl -s --max-time 2 -N "${url}api/events" | head -2 | tr '\n' ' ' || true
echo

echo "=== выход и проверка журнала ==="
stop_gui "$url"
tail -4 "$tmp/out.log"
"$gvim" verify "$journal" | tail -2

echo "=== resume --gui ==="
start_gui "$tmp/out2.log" resume --gui --addr 127.0.0.1:0 --no-open "$journal"
url=$srv_url
echo "url: $url"
curl -s --max-time 5 "${url}api/state?cols=31&rows=11" > "$tmp/resumed.json"
python3 - "$tmp/resumed.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d['sequence'] == 4, d['sequence']
assert 'продолжение сессии' in d['message'], d['message']
print('  продолжение:', d['player'], 'ход', d['turn'], '|', d['message'])
PY

curl -s --max-time 5 -X POST -H 'Content-Type: application/json' \
  -d '{"kind":"move","dir":"down"}' "${url}api/command?cols=31&rows=11" > "$tmp/after.json"
python3 - "$tmp/after.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d['sequence'] == 5, d['sequence']
print('  после шага: ход', d['turn'], 'транзакций', d['sequence'], '|', d['message'])
PY

stop_gui "$url"
"$gvim" verify "$journal" | tail -2

echo GUI_E2E_OK
