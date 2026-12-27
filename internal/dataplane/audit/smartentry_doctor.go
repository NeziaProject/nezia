// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package audit

import (
	"context"
	"os/exec"
	"strings"
)

// SmartEntryDoctor captures host-level Mode B Smart Entry & Multi-Exit health checks for `nezia doctor`.
type SmartEntryDoctor struct {
	BrainTablePresent bool   `json:"brain_table_present"`
	MTLSTablePresent  bool   `json:"mtls_table_present"`
	IPRuleFWMark0x10  bool   `json:"ip_rule_fwmark_0x10"`
	Table100Blackhole bool   `json:"table_100_blackhole"`
	Table100ActiveDev string `json:"table_100_active_dev,omitempty"`
	EmbeddedDNS5353Up bool   `json:"embedded_dns_5353_up"`
}

// InspectSmartEntry inspects live kernel nftables, policy routing table 100, and :5353 DNS socket.
func InspectSmartEntry(ctx context.Context) *SmartEntryDoctor {
	out := &SmartEntryDoctor{}
	if raw, err := exec.CommandContext(ctx, "nft", "list", "tables").Output(); err == nil {
		s := string(raw)
		out.BrainTablePresent = strings.Contains(s, "table inet brain")
		out.MTLSTablePresent = strings.Contains(s, "table inet nezia_mtls")
	}
	if raw, err := exec.CommandContext(ctx, "ip", "rule", "show").Output(); err == nil {
		s := string(raw)
		out.IPRuleFWMark0x10 = strings.Contains(s, "fwmark 0x10") && strings.Contains(s, "lookup 100")
	}
	if raw, err := exec.CommandContext(ctx, "ip", "route", "show", "table", "100").Output(); err == nil {
		for line := range strings.SplitSeq(string(raw), "\n") {
			t := strings.TrimSpace(line)
			if strings.HasPrefix(t, "blackhole default") {
				out.Table100Blackhole = true
			}
			if strings.HasPrefix(t, "default dev ") {
				fields := strings.Fields(t)
				if len(fields) >= 3 {
					out.Table100ActiveDev = fields[2]
				}
			}
		}
	}
	if raw, err := exec.CommandContext(ctx, "ss", "-Huln", "sport = :5353").Output(); err == nil {
		out.EmbeddedDNS5353Up = strings.TrimSpace(string(raw)) != ""
	}
	return out
}
