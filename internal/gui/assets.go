package gui

import "embed"

// assets — встроенная страница GUI: HTML, стили и canvas-рендерер.
// Благодаря //go:embed игра остаётся одним бинарником и не требует
// файлов рядом с собой (как и терминальная версия).
//
//go:embed assets
var assets embed.FS
