// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package audit

import (
	"fmt"
	"net/netip"
	"regexp"
	"sort"
	"strings"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

var reACLComment = regexp.MustCompile(`[^a-zA-Z0-9_.-]`)

// filterAndPreparePortACLs excludes ACL-scoped ports from public udp/tcp allow sets
// (while refusing to scope active SSH ports to prevent self-lockout) and returns
// validated nftables rule lines for each PortACL.
func filterAndPreparePortACLs(
	sshPorts, udpPorts, tcpPorts []int,
	acls []agentv1.PortACL,
) (pubUDP, pubTCP []int, rules []string, err error) {
	if len(acls) == 0 {
		return udpPorts, tcpPorts, nil, nil
	}
	sshSet := make(map[int]bool, len(sshPorts))
	for _, p := range sshPorts {
		sshSet[p] = true
	}
	restrictedUDP := make(map[int]bool)
	restrictedTCP := make(map[int]bool)

	for _, acl := range acls {
		if acl.Port < 1 || acl.Port > 65535 || len(acl.AllowedSources) == 0 {
			continue
		}
		proto := strings.ToLower(strings.TrimSpace(acl.Protocol))
		if proto != "udp" && proto != "tcp" {
			return nil, nil, nil, fmt.Errorf("invalid port ACL protocol %q", acl.Protocol)
		}
		if proto == "tcp" && sshSet[acl.Port] {
			continue // Anti-lockout: never apply PortACL to active SSH ports.
		}
		v4, v6, parseErr := splitACLPrefixes(acl.AllowedSources)
		if parseErr != nil {
			return nil, nil, nil, parseErr
		}
		if len(v4) == 0 && len(v6) == 0 {
			continue
		}
		if proto == "udp" {
			restrictedUDP[acl.Port] = true
		} else {
			restrictedTCP[acl.Port] = true
		}
		comment := ""
		if name := reACLComment.ReplaceAllString(strings.TrimSpace(acl.InterfaceName), ""); name != "" {
			comment = fmt.Sprintf(` comment "nezia-acl:%s"`, name)
		}
		if len(v4) > 0 {
			rules = append(rules, fmt.Sprintf("\t\tip saddr { %s } %s dport %d accept%s\n", strings.Join(v4, ", "), proto, acl.Port, comment))
		}
		if len(v6) > 0 {
			rules = append(rules, fmt.Sprintf("\t\tip6 saddr { %s } %s dport %d accept%s\n", strings.Join(v6, ", "), proto, acl.Port, comment))
		}
	}

	pubUDP = excludePorts(udpPorts, restrictedUDP)
	pubTCP = excludePorts(tcpPorts, restrictedTCP)
	return pubUDP, pubTCP, rules, nil
}

func splitACLPrefixes(raw []string) (v4, v6 []string, err error) {
	var p4, p6 []netip.Prefix
	for _, item := range raw {
		s := strings.TrimSpace(item)
		if s == "" {
			continue
		}
		var pfx netip.Prefix
		if p, pErr := netip.ParsePrefix(s); pErr == nil {
			pfx = p.Masked()
		} else if a, aErr := netip.ParseAddr(s); aErr == nil {
			a = a.Unmap()
			bits := 128
			if a.Is4() {
				bits = 32
			}
			pfx = netip.PrefixFrom(a, bits)
		} else {
			return nil, nil, fmt.Errorf("invalid port ACL source %q", item)
		}
		if pfx.Addr().Is4() {
			p4 = append(p4, pfx)
		} else {
			p6 = append(p6, pfx)
		}
	}
	return pruneOverlappingACLPrefixes(p4), pruneOverlappingACLPrefixes(p6), nil
}

// pruneOverlappingACLPrefixes removes redundant sub-prefixes so nftables never rejects
// a PortACL anonymous set with "conflicting intervals" (M-23).
func pruneOverlappingACLPrefixes(in []netip.Prefix) []string {
	sort.Slice(in, func(i, j int) bool {
		if in[i].Bits() != in[j].Bits() {
			return in[i].Bits() < in[j].Bits()
		}
		return in[i].String() < in[j].String()
	})
	kept := make([]netip.Prefix, 0, len(in))
	for _, p := range in {
		covered := false
		for _, k := range kept {
			if k.Contains(p.Addr()) && k.Bits() <= p.Bits() {
				covered = true
				break
			}
		}
		if !covered {
			kept = append(kept, p)
		}
	}
	out := make([]string, 0, len(kept))
	for _, p := range kept {
		out = append(out, p.String())
	}
	sort.Strings(out)
	return out
}

func excludePorts(in []int, blocked map[int]bool) []int {
	if len(blocked) == 0 {
		return in
	}
	out := make([]int, 0, len(in))
	for _, p := range in {
		if !blocked[p] {
			out = append(out, p)
		}
	}
	return out
}
