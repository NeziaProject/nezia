// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package audit

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

const defaultMTLSPort = 8443

func inspectHostNetworkSecurity(nftRuleset string, sa *agentv1.SystemAudit) {
	tcp4, _ := os.ReadFile("/proc/net/tcp")
	tcp6, _ := os.ReadFile("/proc/net/tcp6")
	EvaluateHostNetworkSecurity(string(tcp4), string(tcp6), nftRuleset, sa)
}

// EvaluateHostNetworkSecurity checks for exposed non-loopback :8443 without nftables ip saddr
// restriction (CRITICAL, H-03/H-10) and nezia_mesh vs external forward policy drop conflicts (H-08/H-10).
func EvaluateHostNetworkSecurity(procNetTCP, procNetTCP6, nftRuleset string, sa *agentv1.SystemAudit) {
	if HasNonLoopbackTCPListener(procNetTCP, procNetTCP6, defaultMTLSPort) && !HasMTLSAllowlistNFT(nftRuleset, defaultMTLSPort) {
		sa.CriticalIssues = append(sa.CriticalIssues,
			"CRITICAL: Fleet mTLS port :8443 is listening on a non-loopback address without nftables ip saddr restriction — enable nezia_mtls allowlist immediately")
	}

	if conflicts := FindMeshForwardDropConflicts(nftRuleset); len(conflicts) > 0 {
		for _, c := range conflicts {
			sa.Issues = append(sa.Issues, fmt.Sprintf(
				"nftables mesh conflict: table inet nezia_mesh is active alongside %s %s/%s (policy drop) without `meta mark 0x4e5a accept` — run: nft insert rule %s %s %s meta mark 0x4e5a accept",
				c.family, c.table, c.chain, c.family, c.table, c.chain,
			))
		}
	}
}

// HasNonLoopbackTCPListener inspects /proc/net/tcp and /proc/net/tcp6 lines for LISTEN (0A) sockets
// bound to port on any non-loopback address (0.0.0.0, ::, or external interface IP).
func HasNonLoopbackTCPListener(procTCP, procTCP6 string, port int) bool {
	portHex := fmt.Sprintf("%04X", port)
	check := func(raw string, isV6 bool) bool {
		for line := range strings.SplitSeq(raw, "\n") {
			fields := strings.Fields(line)
			if len(fields) < 4 || fields[3] != "0A" { // 0A == TCP_LISTEN
				continue
			}
			addrHex, pHex, ok := strings.Cut(fields[1], ":")
			if !ok || !strings.EqualFold(pHex, portHex) {
				continue
			}
			if !isLoopbackProcAddr(addrHex, isV6) {
				return true
			}
		}
		return false
	}
	return check(procTCP, false) || check(procTCP6, true)
}

func isLoopbackProcAddr(hexAddr string, isV6 bool) bool {
	h := strings.ToUpper(strings.TrimSpace(hexAddr))
	if !isV6 {
		// /proc/net/tcp stores IPv4 in little-endian: 127.x.y.z ends with "7F" (e.g. 0100007F).
		return len(h) == 8 && strings.HasSuffix(h, "7F")
	}
	// /proc/net/tcp6 loopback ::1 is 00000000000000000000000001000000 (or 00000000000000000000000000000001 on BE).
	return h == "00000000000000000000000001000000" || h == "00000000000000000000000000000001"
}

// HasMTLSAllowlistNFT reports whether nftRuleset restricts tcp dport <port> by source IP (or drops external access).
func HasMTLSAllowlistNFT(nftRuleset string, port int) bool {
	portStr := strconv.Itoa(port)
	hasDrop := false
	hasSaddrAllow := false
	hasInputPolicyDrop := false
	inChain, isInput := false, false
	for line := range strings.SplitSeq(nftRuleset, "\n") {
		trim := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trim, "chain "):
			inChain = true
			isInput = strings.Contains(trim, "hook input")
			if isInput && strings.Contains(trim, "policy drop") {
				hasInputPolicyDrop = true
			}
		case inChain && trim == "}":
			inChain, isInput = false, false
		case inChain:
			if strings.Contains(trim, "hook input") {
				isInput = true
			}
			if isInput && strings.Contains(trim, "policy drop") {
				hasInputPolicyDrop = true
			}
		}
		if !strings.Contains(trim, "tcp dport") || !ruleMentionsPort(trim, portStr) {
			continue
		}
		if strings.Contains(trim, "drop") || strings.Contains(trim, "reject") {
			hasDrop = true
		}
		if (strings.Contains(trim, "ip saddr") || strings.Contains(trim, "ip6 saddr")) && strings.Contains(trim, "accept") {
			hasSaddrAllow = true
		}
	}
	if strings.Contains(nftRuleset, "table inet nezia_mtls") && hasDrop {
		return true
	}
	return hasSaddrAllow && (hasDrop || hasInputPolicyDrop)
}

// FindMeshForwardDropConflicts detects external ip/inet forward chains with policy drop
// that lack `meta mark 0x4e5a accept` while table inet nezia_mesh is active (H-08).
func FindMeshForwardDropConflicts(ruleset string) []nftChainRef {
	if !strings.Contains(ruleset, "table inet nezia_mesh") {
		return nil
	}
	var (
		conflicts  []nftChainRef
		fam, tbl   string
		chn        string
		inChain    bool
		isForward  bool
		policyDrop bool
		hasMark    bool
	)
	flush := func() {
		if inChain && isForward && policyDrop && !hasMark && (fam == "inet" || fam == "ip") && !strings.HasPrefix(tbl, "nezia_") && tbl != "" && chn != "" {
			conflicts = append(conflicts, nftChainRef{family: fam, table: tbl, chain: chn})
		}
		inChain, isForward, policyDrop, hasMark = false, false, false, false
	}
	for line := range strings.SplitSeq(ruleset, "\n") {
		trim := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trim, "table "):
			flush()
			if p := strings.Fields(trim); len(p) >= 3 {
				fam, tbl = p[1], p[2]
			}
		case strings.HasPrefix(trim, "chain "):
			flush()
			if p := strings.Fields(trim); len(p) >= 2 {
				chn = p[1]
				inChain = true
				if strings.Contains(trim, "hook forward") {
					isForward = true
				}
				if strings.Contains(trim, "policy drop") {
					policyDrop = true
				}
				if strings.Contains(trim, "0x4e5a") && strings.Contains(trim, "accept") {
					hasMark = true
				}
				if strings.HasSuffix(trim, "}") {
					flush()
				}
			}
		case inChain && trim == "}":
			flush()
		case inChain:
			if strings.Contains(trim, "hook forward") {
				isForward = true
			}
			if strings.Contains(trim, "policy drop") {
				policyDrop = true
			}
			if strings.Contains(trim, "0x4e5a") && strings.Contains(trim, "accept") {
				hasMark = true
			}
		}
	}
	flush()
	return conflicts
}
