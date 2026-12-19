// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package webui embeds the compiled Svelte 5 Progressive PWA bundle.
package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var embedded embed.FS

// DistFS returns the sub-filesystem rooted at the built Svelte 5 dist/ assets.
func DistFS() (fs.FS, error) {
	return fs.Sub(embedded, "dist")
}
