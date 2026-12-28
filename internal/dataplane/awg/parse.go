// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package awg

import (
	"strings"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

// ParsePeerBlocks splits a WireGuard/AWG INI config into the [Interface] prefix and parsed [Peer] entries.
// Line-oriented parsing prevents comments containing "[peer]" from truncating [Interface] (H-06)
// and preserves Endpoint / PersistentKeepalive fields on Safe-Merge external peers.
func ParsePeerBlocks(conf string) (ifaceBlock string, peers []agentv1.Peer) {
	lines := strings.Split(conf, "\n")
	var ifaceLines []string
	inPeers := false
	var cur *agentv1.Peer
	flush := func() {
		if cur != nil && cur.PublicKey != "" && cur.AllowedIPs != "" {
			peers = append(peers, *cur)
		}
		cur = nil
	}
	for _, raw := range lines {
		line := strings.TrimSpace(strings.SplitN(raw, "#", 2)[0])
		if strings.HasPrefix(line, "[") {
			if strings.EqualFold(line, "[Peer]") {
				inPeers = true
				flush()
				cur = &agentv1.Peer{}
				continue
			}
			if inPeers {
				flush()
				continue
			}
		}
		if !inPeers {
			ifaceLines = append(ifaceLines, raw)
			continue
		}
		if cur == nil || line == "" {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "publickey":
			cur.PublicKey = strings.TrimSpace(v)
		case "presharedkey":
			cur.PresharedKey = strings.TrimSpace(v)
		case "allowedips":
			cur.AllowedIPs = strings.TrimSpace(v)
		case "endpoint":
			cur.Endpoint = strings.TrimSpace(v)
		case "persistentkeepalive":
			cur.PersistentKeepalive = strings.TrimSpace(v)
		}
	}
	flush()
	if !inPeers {
		return conf, nil
	}
	return strings.Join(ifaceLines, "\n"), peers
}

func renderPeers(peers []agentv1.Peer) string {
	var b strings.Builder
	for _, p := range peers {
		pub := sanitizePeerField(p.PublicKey)
		allowed := sanitizePeerField(p.AllowedIPs)
		if pub == "" || allowed == "" {
			continue
		}
		b.WriteString("\n[Peer]\nPublicKey = ")
		b.WriteString(pub)
		b.WriteString("\n")
		if psk := sanitizePeerField(p.PresharedKey); psk != "" {
			b.WriteString("PresharedKey = ")
			b.WriteString(psk)
			b.WriteString("\n")
		}
		b.WriteString("AllowedIPs = ")
		b.WriteString(allowed)
		b.WriteString("\n")
		if ep := sanitizePeerField(p.Endpoint); ep != "" {
			b.WriteString("Endpoint = ")
			b.WriteString(ep)
			b.WriteString("\n")
		}
		if ka := sanitizePeerField(p.PersistentKeepalive); ka != "" {
			b.WriteString("PersistentKeepalive = ")
			b.WriteString(ka)
			b.WriteString("\n")
		}
	}
	return b.String()
}

func sanitizePeerField(v string) string {
	v = strings.TrimSpace(v)
	if strings.ContainsAny(v, "\r\n\x00") {
		return ""
	}
	return v
}
