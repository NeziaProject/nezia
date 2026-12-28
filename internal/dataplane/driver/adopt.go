// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package driver

import (
	"encoding/json"
	"strings"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

type amneziaClientEntry struct {
	ClientID string `json:"clientId"`
	UserData struct {
		ClientName string `json:"clientName"`
	} `json:"userData"`
}

// ParseClientsTable parses Amnezia's clientsTable JSON into map[publicKey]clientName.
func ParseClientsTable(rawJSON string) map[string]string {
	out := make(map[string]string)
	if strings.TrimSpace(rawJSON) == "" {
		return out
	}
	var entries []amneziaClientEntry
	if err := json.Unmarshal([]byte(rawJSON), &entries); err != nil {
		return out
	}
	for _, e := range entries {
		pub := strings.TrimSpace(e.ClientID)
		name := strings.TrimSpace(e.UserData.ClientName)
		if pub != "" && name != "" {
			out[pub] = name
		}
	}
	return out
}

// ParseAWGFull extracts safe public [Interface] params (NEVER PrivateKey or shell hooks)
// and all [Peer] entries, enriching names from clientsTable or INI comments.
func ParseAWGFull(confText, clientsTableJSON string) (iface map[string]string, peers []agentv1.AdoptedPeer, subnetPrefix string) {
	names := ParseClientsTable(clientsTableJSON)
	iface = make(map[string]string)
	section := ""
	var cur *agentv1.AdoptedPeer
	pendingName := ""

	flush := func() {
		if cur != nil && cur.PublicKey != "" && cur.AllowedIPs != "" {
			if cur.ClientName == "" {
				cur.ClientName = names[cur.PublicKey]
			}
			peers = append(peers, *cur)
		}
		cur = nil
	}

	for raw := range strings.SplitSeq(confText, "\n") {
		trimmed := strings.TrimSpace(raw)
		if after, ok := strings.CutPrefix(trimmed, "#"); ok {
			c := strings.TrimSpace(after)
			if c == "" || strings.HasPrefix(c, "-") || strings.HasPrefix(c, "=") {
				continue
			}
			for _, pfx := range []string{"Name =", "Name:", "Client =", "Client:"} {
				if after, ok := strings.CutPrefix(c, pfx); ok {
					c = strings.TrimSpace(after)
					break
				}
			}
			if section == "[peer]" && cur != nil {
				if cur.ClientName == "" && !isBoilerplateComment(c) {
					cur.ClientName = c
				}
			} else if !isBoilerplateComment(c) {
				pendingName = c
			}
			continue
		}
		line := strings.TrimSpace(strings.SplitN(raw, "#", 2)[0])
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") {
			flush()
			section = strings.ToLower(line)
			if section == "[peer]" {
				cur = &agentv1.AdoptedPeer{ClientName: pendingName, Protocol: "awg"}
			}
			pendingName = ""
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch section {
		case "[interface]":
			switch strings.ToLower(k) {
			case "privatekey", "postup", "postdown", "preup", "predown", "table", "saveconfig":
				// Never export server private key or host shell hooks (ADR-0005/0011, H-07).
			case "address":
				ip, _, _ := strings.Cut(strings.SplitN(v, ",", 2)[0], "/")
				parts := strings.Split(strings.TrimSpace(ip), ".")
				if len(parts) == 4 {
					subnetPrefix = strings.Join(parts[:3], ".")
				}
			default:
				iface[k] = v
			}
		case "[peer]":
			if cur == nil {
				continue
			}
			switch strings.ToLower(k) {
			case "publickey":
				cur.PublicKey = v
			case "allowedips":
				cur.AllowedIPs = v
			case "presharedkey":
				cur.PresharedKey = v
			}
		}
	}
	flush()
	return iface, peers, subnetPrefix
}

func isBoilerplateComment(s string) bool {
	low := strings.ToLower(s)
	return len(s) > 80 ||
		strings.HasPrefix(low, "managed by") ||
		strings.HasPrefix(low, "auto-generated") ||
		strings.HasPrefix(low, "do not edit")
}
