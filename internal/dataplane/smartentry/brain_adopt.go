// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package smartentry

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

type externalNFTChain struct {
	family string
	table  string
	chain  string
}

func ownsBrainNFT() bool {
	_, err := os.Stat(brainNFTPath)
	return err == nil
}

// needsLegacyBrainMigration detects a pre-Nezia `table inet brain` whose `set vpn_dst`
// lacks `flags dynamic` (causing `nft -f` "File exists"), and snapshots its live IPv4 elements (P0-6).
func needsLegacyBrainMigration(ctx context.Context) (recreate bool, savedIPs []string) {
	out, err := exec.CommandContext(ctx, "nft", "list", "set", "inet", "brain", "vpn_dst").Output()
	if err != nil {
		return false, nil
	}
	if setHasDynamicFlag(string(out)) {
		return false, nil
	}
	jOut, jErr := exec.CommandContext(ctx, "nft", "-j", "list", "set", "inet", "brain", "vpn_dst").Output()
	if jErr == nil {
		savedIPs = parseNFTSetIPv4Elements(jOut)
	}
	return true, savedIPs
}

func setHasDynamicFlag(setListing string) bool {
	for line := range strings.SplitSeq(setListing, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "flags ") && strings.Contains(t, "dynamic") {
			return true
		}
	}
	return false
}

// parseNFTSetIPv4Elements extracts valid IPv4 addresses from `nft -j list set inet brain vpn_dst`.
func parseNFTSetIPv4Elements(raw []byte) []string {
	var doc struct {
		NFTables []struct {
			Set *struct {
				Elem []json.RawMessage `json:"elem"`
			} `json:"set"`
		} `json:"nftables"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil
	}
	seen := make(map[string]bool)
	var ips []string
	addIP := func(s string) {
		addr, err := netip.ParseAddr(strings.TrimSpace(s))
		if err != nil || !addr.Is4() {
			return
		}
		norm := addr.String()
		if !seen[norm] {
			seen[norm] = true
			ips = append(ips, norm)
		}
	}
	for _, entry := range doc.NFTables {
		if entry.Set == nil {
			continue
		}
		for _, elem := range entry.Set.Elem {
			var plain string
			if json.Unmarshal(elem, &plain) == nil {
				addIP(plain)
				continue
			}
			var wrapped struct {
				Elem struct {
					Val string `json:"val"`
				} `json:"elem"`
			}
			if json.Unmarshal(elem, &wrapped) == nil && wrapped.Elem.Val != "" {
				addIP(wrapped.Elem.Val)
			}
		}
	}
	return ips
}

// RenderVPNDstRestore renders an idempotent `add element inet brain vpn_dst` block
// used during Safe Adoption when recreating a legacy `table inet brain` without `flags dynamic`.
func RenderVPNDstRestore(ips []string, timeoutSec int) string {
	if len(ips) == 0 {
		return ""
	}
	if timeoutSec <= 0 {
		timeoutSec = 7200
	}
	var b strings.Builder
	const chunkSize = 128
	for i := 0; i < len(ips); i += chunkSize {
		end := min(i+chunkSize, len(ips))
		elems := make([]string, end-i)
		for j, ip := range ips[i:end] {
			elems[j] = fmt.Sprintf("%s timeout %ds", ip, timeoutSec)
		}
		fmt.Fprintf(&b, "add element inet brain vpn_dst { %s }\n", strings.Join(elems, ", "))
	}
	return b.String()
}

// FindExternalSmartEntryConflicts parses `nft list ruleset` for:
// 1) external ip/inet input chains with `policy drop` lacking `dport <dnsPort>`
// 2) external ip/inet prerouting NAT chains with conflicting `dport 53` dnat/redirect rules (P1-2).
func FindExternalSmartEntryConflicts(ruleset string, dnsPort int) (inputDrops []externalNFTChain, dnat53 []string) {
	sc := externalConflictScanner{portStr: strconv.Itoa(dnsPort)}
	for line := range strings.SplitSeq(ruleset, "\n") {
		sc.scanLine(strings.TrimSpace(line))
	}
	sc.flush()
	return sc.inputDrops, sc.dnat53
}

type externalConflictScanner struct {
	portStr    string
	fam, tbl   string
	chn        string
	inChain    bool
	isInput    bool
	isPreroute bool
	policyDrop bool
	allowsDNS  bool
	inputDrops []externalNFTChain
	dnat53     []string
}

func (s *externalConflictScanner) isExternal() bool {
	return (s.fam == "inet" || s.fam == "ip") && s.tbl != "" && s.tbl != "brain" && !strings.HasPrefix(s.tbl, "nezia_")
}

func (s *externalConflictScanner) flush() {
	if s.inChain && s.isInput && s.policyDrop && !s.allowsDNS && s.isExternal() {
		s.inputDrops = append(s.inputDrops, externalNFTChain{family: s.fam, table: s.tbl, chain: s.chn})
	}
	s.inChain, s.isInput, s.isPreroute, s.policyDrop, s.allowsDNS = false, false, false, false, false
}

func (s *externalConflictScanner) scanLine(trim string) {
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

func (s *externalConflictScanner) inspectBody(trim string) {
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
	if s.isPreroute && s.isExternal() &&
		strings.Contains(trim, "dport 53") && (strings.Contains(trim, "dnat") || strings.Contains(trim, "redirect")) {
		s.dnat53 = append(s.dnat53, fmt.Sprintf("%s %s/%s: %s", s.fam, s.tbl, s.chn, trim))
	}
}

// ensureBrainExternalCompatibility runs pre-flight checks before adopting `table inet brain`
// or stopping legacy `smartdns` (P1-2): fails closed on conflicting external dnat :53 rules and
// opens `dnsPort` in external `policy drop` input chains.
func ensureBrainExternalCompatibility(ctx context.Context, dnsPort int, log *slog.Logger) error {
	out, err := exec.CommandContext(ctx, "nft", "list", "ruleset").Output()
	if err != nil {
		return nil
	}
	inputDrops, dnat53 := FindExternalSmartEntryConflicts(string(out), dnsPort)
	if len(dnat53) > 0 {
		return fmt.Errorf("conflicting external DNS NAT rule(s) detected (%s) — remove legacy dnat :53 before enabling Smart Entry", strings.Join(dnat53, "; "))
	}
	portStr := strconv.Itoa(dnsPort)
	for _, c := range inputDrops {
		for _, proto := range []string{"udp", "tcp"} {
			if addOut, aErr := exec.CommandContext(ctx, "nft", "insert", "rule", c.family, c.table, c.chain, //nolint:gosec // validated chain ref and integer DNS port
				proto, "dport", portStr, "accept", "comment", `"nezia-smartentry-dns"`).CombinedOutput(); aErr != nil {
				return fmt.Errorf("external input policy drop chain %s %s/%s blocks embedded DNS port %d: %w (%s)",
					c.family, c.table, c.chain, dnsPort, aErr, strings.TrimSpace(string(addOut)))
			}
		}
		if log != nil {
			log.Info("opened embedded DNS port in external input policy drop chain", "table", c.family+" "+c.table, "chain", c.chain, "port", dnsPort)
		}
	}
	return nil
}
