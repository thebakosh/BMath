// Package web встраивает шаблоны и статику в бинарник — на сервер кладётся один файл.
package web

import "embed"

//go:embed templates static
var FS embed.FS
