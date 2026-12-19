"use strict";

// Клиент GUI — тонкий: правила, туман войны и окно мира уже посчитаны
// сервером (internal/gui/state.go). Здесь только раскладка пикселей
// и отправка команд, поэтому JS не может «разойтись» с движком.

// Поверхности: порядок совпадает с engine.Terrain в Go.
const TERRAIN = [
  { glyph: "~", bright: "#4d9dff", dim: "#22508c", tile: "#0f1a28" },
  { glyph: ".", bright: "#7fdb7f", dim: "#39663c", tile: "#111d14" },
  { glyph: "♣", bright: "#46c46a", dim: "#245f36", tile: "#101c0f" },
  { glyph: "^", bright: "#e2c56a", dim: "#7d6a35", tile: "#1a1710" },
  { glyph: "▲", bright: "#dcdcdc", dim: "#5f6165", tile: "#1a1c1f" },
];

const PLAYER_COLOR = "#ffd166";
const FOG = "#161c24";
const BACKGROUND = "#0d1117";
const FONT = '"SF Mono", "JetBrains Mono", Menlo, Consolas, monospace';

// Коды клеток приходят с сервера: младшие 3 бита — поверхность,
// старшие — видимость (0 туман, 1 открыта, 2 в обзоре).
const TERRAIN_MASK = 0x7;
const VIS_SHIFT = 3;

// Та же раскладка, что в терминале (engine.keyBindings).
const KEY_DIRS = {
  q: "up-left",
  w: "up",
  e: "up-right",
  a: "left",
  d: "right",
  z: "down-left",
  x: "down-right",
  s: "down",
};

const canvas = document.getElementById("map");
const ctx = canvas.getContext("2d");
const statusEl = document.getElementById("status");
const messageEl = document.getElementById("message");
const hintEl = document.getElementById("hint");
const quitEl = document.getElementById("quit");

let snap = null;
let pending = false;
let busy = false;
let quitSent = false;

// measure переводит размер окна в размер карты в клетках: слишком мелкая
// клетка нечитаема, слишком крупная — карта «съедает» весь экран.
function measure() {
  const w = canvas.clientWidth || window.innerWidth;
  const h = canvas.clientHeight || window.innerHeight;
  const cell = Math.min(56, Math.max(10, Math.round(Math.min(w / 53, h / 27))));
  return {
    cols: Math.max(16, Math.floor(w / cell)),
    rows: Math.max(8, Math.floor(h / cell)),
  };
}

async function refresh() {
  if (quitSent) return;
  if (busy) {
    pending = true;
    return;
  }
  busy = true;
  try {
    const { cols, rows } = measure();
    const res = await fetch(`/api/state?cols=${cols}&rows=${rows}`, { cache: "no-store" });
    if (!res.ok) throw new Error(await res.text());
    snap = await res.json();
    draw();
  } catch (err) {
    statusEl.textContent = "нет связи с gvim: " + err.message;
  } finally {
    busy = false;
    if (pending && !quitSent) {
      pending = false;
      refresh();
    }
  }
}


// draw рисует снимок в canvas. Клетка мира = клетка экрана, как в TUI.
function draw() {
  if (!snap) return;
  const cssW = canvas.clientWidth || window.innerWidth;
  const cssH = canvas.clientHeight || window.innerHeight;
  const dpr = window.devicePixelRatio || 1;
  const pxW = Math.round(cssW * dpr);
  const pxH = Math.round(cssH * dpr);
  if (canvas.width !== pxW || canvas.height !== pxH) {
    canvas.width = pxW;
    canvas.height = pxH;
  }
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  ctx.fillStyle = BACKGROUND;
  ctx.fillRect(0, 0, cssW, cssH);

  const cell = Math.max(4, Math.floor(Math.min(cssW / snap.cols, cssH / snap.rows)));
  const ox = Math.floor((cssW - cell * snap.cols) / 2);
  const oy = Math.floor((cssH - cell * snap.rows) / 2);
  const fontSize = Math.max(8, Math.round(cell * 0.78));
  ctx.font = `${fontSize}px ${FONT}`;
  ctx.textAlign = "center";
  ctx.textBaseline = "middle";

  for (let i = 0; i < snap.cells.length; i++) {
    const code = snap.cells[i];
    const x = ox + (i % snap.cols) * cell;
    const y = oy + Math.floor(i / snap.cols) * cell;
    const vis = code >> VIS_SHIFT;
    if (vis === 0) {
      ctx.fillStyle = FOG;
      ctx.fillRect(x, y, cell, cell);
      continue;
    }
    const t = TERRAIN[code & TERRAIN_MASK] || TERRAIN[TERRAIN.length - 1];
    ctx.fillStyle = t.tile;
    ctx.fillRect(x, y, cell, cell);
    // Открытая, но не видимая клетка — приглушённая, как в терминале.
    ctx.globalAlpha = vis === 2 ? 1 : 0.55;
    ctx.fillStyle = vis === 2 ? t.bright : t.dim;
    ctx.fillText(t.glyph, x + cell / 2, y + cell / 2 + fontSize * 0.06);
    ctx.globalAlpha = 1;
  }

  const px = ox + (snap.player_at % snap.cols) * cell;
  const py = oy + Math.floor(snap.player_at / snap.cols) * cell;
  ctx.fillStyle = "rgba(255, 209, 102, 0.16)";
  ctx.fillRect(px, py, cell, cell);
  ctx.fillStyle = PLAYER_COLOR;
  ctx.font = `bold ${fontSize}px ${FONT}`;
  ctx.fillText("@", px + cell / 2, py + cell / 2 + fontSize * 0.06);
  ctx.font = `${fontSize}px ${FONT}`;

  updateHud();
}

function updateHud() {
  const s = snap;
  statusEl.textContent =
    ` шаги ${s.steps}/${s.max_steps}   ход ${s.turn}   клетка (${s.player.x},${s.player.y}) ${s.terrain}` +
    `   seed ${s.seed}   открыто клеток: ${s.explored}   транзакций: ${s.sequence}   обзор ${s.rules.sight_radius} км`;
  messageEl.textContent = s.message || "";
  hintEl.textContent = s.hint + (s.journal ? "   журнал: " + s.journal : "");
}

// send отправляет команду движку. Ответ сервера — уже новый снимок,
// поэтому отдельный перезапрос состояния не нужен.
async function send(kind, dir) {
  if (quitSent) return;
  try {
    const { cols, rows } = measure();
    const res = await fetch(`/api/command?cols=${cols}&rows=${rows}`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(dir ? { kind, dir } : { kind }),
    });
    if (!res.ok) {
      messageEl.textContent = await res.text();
      return;
    }
    snap = await res.json();
    draw();
  } catch (err) {
    statusEl.textContent = "нет связи с gvim: " + err.message;
  }
}

// quit завершает сервер: журнал закрывается, CLI печатает итог сессии.
async function quit() {
  if (quitSent) return;
  quitSent = true;
  try {
    await fetch("/api/quit", { method: "POST" });
  } catch (err) {
    // сокет уже закрыт — это и есть цель
  }
  statusEl.textContent = "сессия завершена — окно можно закрыть";
  messageEl.textContent = "";
  window.close();
}

window.addEventListener("keydown", (ev) => {
  if (ev.metaKey || ev.ctrlKey || ev.altKey || ev.repeat) return;
  const key = ev.key.length === 1 ? ev.key.toLowerCase() : ev.key;
  if (key === "Escape") {
    ev.preventDefault();
    quit();
    return;
  }
  if (key === "r") {
    ev.preventDefault();
    send("rest");
    return;
  }
  const dir = KEY_DIRS[key];
  if (dir) {
    ev.preventDefault();
    send("move", dir);
  }
});

// SSE сообщает, что состояние изменилось — в том числе из другого окна.
const events = new EventSource("/api/events");
events.addEventListener("tick", () => refresh());

let resizeTimer = 0;
window.addEventListener("resize", () => {
  clearTimeout(resizeTimer);
  resizeTimer = setTimeout(refresh, 120);
});

quitEl.addEventListener("click", quit);
refresh();

