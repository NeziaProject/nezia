// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/store"
	"github.com/NeziaProject/nezia/internal/dataplane/driver"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

func resolvePromoteMTLSAddr(ctx context.Context, raw string) string {
	s := strings.TrimSpace(raw)
	if !strings.EqualFold(s, "auto") && !strings.EqualFold(s, "auto:8443") {
		return s
	}
	if ip := detectDefaultRouteIP(ctx); ip != "" {
		return ip + ":8443"
	}
	return ":8443"
}

func countOrphanedLocalPeers(ctx context.Context, db *sqlite.DB) int {
	adopted := driver.DiscoverAdopted(ctx)
	if len(adopted) == 0 {
		return 0
	}
	peers, _, err := db.ListPeers(ctx, &store.PeerFilter{Limit: 1000})
	if err != nil {
		return 0
	}
	known := make(map[string]bool, len(peers))
	for i := range peers {
		if peers[i].PublicKey != "" {
			known[peers[i].PublicKey] = true
		}
	}
	orphans := 0
	for i := range adopted {
		for _, ap := range adopted[i].Peers {
			if ap.PublicKey != "" && !known[ap.PublicKey] {
				orphans++
			}
		}
	}
	return orphans
}
