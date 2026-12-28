// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/NeziaProject/nezia/internal/platform/webui"
)

func (s *Server) registerSPARoutes(mux *http.ServeMux) {
	dist, err := webui.DistFS()
	if err != nil {
		return
	}
	fileSrv := http.FileServer(http.FS(dist))

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/sub/") || r.URL.Path == "/sub" ||
			strings.HasPrefix(r.URL.Path, "/invite/") || r.URL.Path == "/invite" {
			writeStealthNotFound(w)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/agent/") {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		clean := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if clean == "" {
			clean = "index.html"
		}

		if strings.HasPrefix(clean, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}

		if strings.HasSuffix(clean, ".webmanifest") {
			w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
		} else if strings.HasSuffix(clean, ".svg") {
			w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
		}

		if _, statErr := fs.Stat(dist, clean); statErr == nil {
			fileSrv.ServeHTTP(w, r)
			return
		}

		// Never serve index.html for missing static assets (prevents SW cache poisoning after OTA).
		if isStaticAssetPath(clean) {
			w.Header().Set("Cache-Control", "no-store")
			http.NotFound(w, r)
			return
		}

		// SPA client-side route fallback to index.html
		indexBytes, idxErr := fs.ReadFile(dist, "index.html")
		if idxErr != nil {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Nezia 2.0 Control Plane API ready (build Svelte 5 WebUI via `task web:build`)"))
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(indexBytes)
	})
}

func isStaticAssetPath(clean string) bool {
	if strings.HasPrefix(clean, "assets/") {
		return true
	}
	switch strings.ToLower(path.Ext(clean)) {
	case ".js", ".mjs", ".css", ".map", ".svg", ".png", ".jpg", ".jpeg", ".webp",
		".ico", ".woff", ".woff2", ".webmanifest", ".json", ".txt", ".xml":
		return true
	default:
		return false
	}
}
