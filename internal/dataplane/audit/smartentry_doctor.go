// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package audit

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// SmartEntryDoctor captures host-level Mode B Smart Entry & Multi-Exit health checks for `nezia doctor`.
type SmartEntryDoctor struct {
	BrainTablePresent          bool     `json:"brain_table_present"`
	MTLSTablePresent           bool     `json:"mtls_table_present"`
	UplinkTablePresent         bool     `json:"uplink_table_present"`
	IPRuleFWMark0x10           bool     `json:"ip_rule_fwmark_0x10"`
	Table100Blackhole          bool     `json:"table_100_blackhole"`
	Table100ActiveDev          string   `json:"table_100_active_dev,omitempty"`
	EmbeddedDNS5353Up          bool     `json:"embedded_dns_5353_up"`
	ExternalInputDropConflicts []string `json:"external_input_drop_conflicts,omitempty"`
	ConflictingDNSNatRules     []string `json:"conflicting_dns_nat_rules,omitempty"`
}

// InspectSmartEntry inspects live kernel nftables, policy routing table 100, and :5353 DNS socket.
func InspectSmartEntry(ctx context.Context) *SmartEntryDoctor {
	out := &SmartEntryDoctor{}
	if raw, err := exec.CommandContext(ctx, "nft", "list", "tables").Output(); err == nil {
		s := string(raw)
		out.BrainTablePresent = strings.Contains(s, "table inet brain")
		out.MTLSTablePresent = strings.Contains(s, "table inet nezia_mtls")
		out.UplinkTablePresent = strings.Contains(s, "table inet nezia_uplink")
	}
	if ruleset, err := exec.CommandContext(ctx, "nft", "list", "ruleset").Output(); err == nil {
		out.ExternalInputDropConflicts, out.ConflictingDNSNatRules = InspectSmartEntryConflicts(string(ruleset), 5353)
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

// InspectSmartEntryConflicts checks an nftables ruleset for external input policy-drop chains
// blocking dnsPort and external prerouting NAT rules hijacking port 53 (P1-2).
func InspectSmartEntryConflicts(ruleset string, dnsPort int) (inputDropConflicts, dnsNatConflicts []string) {
	sc := smartEntryConflictScanner{portStr: strconv.Itoa(dnsPort), dnsPort: dnsPort}
	for line := range strings.SplitSeq(ruleset, "\n") {
		sc.scanLine(strings.TrimSpace(line))
	}
	sc.flush()
	return sc.inputDrops, sc.dnsNats
}

type smartEntryConflictScanner struct {
	portStr    string
	dnsPort    int
	fam, tbl   string
	chn        string
	inChain    bool
	isInput    bool
	isPreroute bool
	policyDrop bool
	allowsDNS  bool
	inputDrops []string
	dnsNats    []string
}

func (s *smartEntryConflictScanner) flush() {
	if s.inChain && s.isInput && s.policyDrop && !s.allowsDNS && isExternalConflictTable(s.fam, s.tbl) {
		s.inputDrops = append(s.inputDrops, fmt.Sprintf("%s %s/%s (policy drop without dport %d)", s.fam, s.tbl, s.chn, s.dnsPort))
	}
	s.inChain, s.isInput, s.isPreroute, s.policyDrop, s.allowsDNS = false, false, false, false, false
}

func (s *smartEntryConflictScanner) scanLine(trim string) {
	switch {
	case strings.HasPrefix(trim, "table "):
		s.flush()
		if p := strings.Fields(trim); len(p) >= 3 {
			s.fam, s.tbl = p[1], p[2]
		}
	case strings.HasPrefix(trim, "chain "):
		s.flush()
		if p := strings.Fields(trim); len(p) >= 2 {
			s.chn, s.inChain = p[1], true
			s.inspectBody(trim)
		}
	case s.inChain && trim == "}":
		s.flush()
	case s.inChain:
		s.inspectBody(trim)
	}
}

func (s *smartEntryConflictScanner) inspectBody(trim string) {
	if strings.Contains(trim, "hook input") {
		s.isInput = true
	}
	if strings.Contains(trim, "hook prerouting") {
		s.isPreroute = true
	}
	if strings.Contains(trim, "policy drop") {
		s.policyDrop = true
	}
	if strings.Contains(trim, "dport") && strings.Contains(trim, s.portStr) && strings.Contains(trim, "accept") {
		s.allowsDNS = true
	}
	if s.isPreroute && isExternalConflictTable(s.fam, s.tbl) &&
		strings.Contains(trim, "dport 53") && (strings.Contains(trim, "dnat") || strings.Contains(trim, "redirect")) {
		s.dnsNats = append(s.dnsNats, fmt.Sprintf("%s %s/%s: %s", s.fam, s.tbl, s.chn, trim))
	}
}

func isExternalConflictTable(fam, tbl string) bool {
	return (fam == "inet" || fam == "ip") && tbl != "" && tbl != "brain" && !strings.HasPrefix(tbl, "nezia_")
}
