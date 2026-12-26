// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"net/http"

	"github.com/NeziaProject/nezia/internal/core/vpn"
)

func (s *Server) handleGenerateCPS(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Preset string `json:"preset"`
		SNI    string `json:"sni"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid CPS generator payload")
			return
		}
	}
	res, err := vpn.GenerateCPS(req.Preset, req.SNI)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
