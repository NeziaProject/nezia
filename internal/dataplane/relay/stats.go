// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package relay

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

type nftJSONDoc struct {
	NFTables []struct {
		Rule *struct {
			Comment string `json:"comment"`
			Expr    []struct {
				Counter *struct {
					Packets int64 `json:"packets"`
					Bytes   int64 `json:"bytes"`
				} `json:"counter"`
			} `json:"expr"`
		} `json:"rule"`
	} `json:"nftables"`
}

// CollectStats reads cumulative byte/packet counters from `nft -j list table ip nezia_relay`.
func CollectStats(ctx context.Context) []agentv1.RelayStat {
	return CollectStatsWith(ctx, execRunner{})
}

// CollectStatsWith collects relay stats using an injected Runner.
func CollectStatsWith(ctx context.Context, run Runner) []agentv1.RelayStat {
	out, err := run.Run(ctx, "", "nft", "-j", "list", "table", "ip", TableName)
	if err != nil {
		return nil
	}
	return ParseNFTStats(out)
}

// ParseNFTStats parses `nft -j` rule counter output into RelayStat slices.
func ParseNFTStats(raw []byte) []agentv1.RelayStat {
	var doc nftJSONDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil
	}
	byID := make(map[int64]*agentv1.RelayStat)
	for _, entry := range doc.NFTables {
		if entry.Rule == nil || entry.Rule.Comment == "" {
			continue
		}
		var (
			id    int64
			isIn  bool
			isOut bool
		)
		switch {
		case strings.HasPrefix(entry.Rule.Comment, "nezia-relay-in-"):
			id, _ = strconv.ParseInt(strings.TrimPrefix(entry.Rule.Comment, "nezia-relay-in-"), 10, 64)
			isIn = true
		case strings.HasPrefix(entry.Rule.Comment, "nezia-relay-out-"):
			id, _ = strconv.ParseInt(strings.TrimPrefix(entry.Rule.Comment, "nezia-relay-out-"), 10, 64)
			isOut = true
		default:
			continue
		}
		if id <= 0 {
			continue
		}
		st, ok := byID[id]
		if !ok {
			st = &agentv1.RelayStat{RelayID: id}
			byID[id] = st
		}
		for _, expr := range entry.Rule.Expr {
			if expr.Counter == nil {
				continue
			}
			if isIn {
				st.BytesIn += expr.Counter.Bytes
				st.PacketsIn += expr.Counter.Packets
			} else if isOut {
				st.BytesOut += expr.Counter.Bytes
				st.PacketsOut += expr.Counter.Packets
			}
		}
	}
	out := make([]agentv1.RelayStat, 0, len(byID))
	for _, st := range byID {
		out = append(out, *st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RelayID < out[j].RelayID })
	return out
}
