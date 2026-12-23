// Package web embeds the built dashboard (web/dist) into the Go binary.
package web

import "embed"

// Dist holds the Vite build output. The directory always contains .gitkeep so
// the Go build works before the frontend has been built.
//
//go:embed all:dist
var Dist embed.FS
