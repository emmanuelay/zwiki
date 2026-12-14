// Package web holds zwiki's browser UI, embedded into the binary.
package web

import "embed"

// Files is the UI: index.html, styles, scripts and the vendored libraries.
//
//go:embed index.html css js img vendor
var Files embed.FS
