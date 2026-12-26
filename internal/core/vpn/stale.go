// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"encoding/json"
	"net"
	"path"
	"strconv"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

// IsPeerConfigStale reports whether an active managed AWG peer's client config
// has drifted from the node's current primary AWG parameters.
//
// Adopted peers, infrastructure peers, peers without a generated RawConf, and
// peers bound to a secondary interface (different from node.InterfaceName) are
// never flagged stale against the primary interface parameters.
// For migrated v1 peers whose ParamsHash is empty, the stored RawConf is
// compared directly against the node's current AWG parameters.
func IsPeerConfigStale(peer *domain.Peer, node *domain.Node) bool {
	if peer == nil || node == nil {
		return false
	}
	if peer.Protocol != domain.ProtocolAWG {
		return false
	}
	if peer.Status != domain.PeerStatusActive && peer.Status != domain.PeerStatusProvisioning {
		return false
	}
	if peer.DeviceType == domain.DeviceInfra {
		return false
	}
	if peer.Origin == domain.PeerOriginAdopted || strings.TrimSpace(peer.RawConf) == "" {
		return false
	}
	if primaryIface := nodePrimaryInterfaceName(node.AWGServerConfig); primaryIface != "" &&
		peer.InterfaceName != "" && peer.InterfaceName != primaryIface {
		return false
	}
	if len(node.AWGClientParams) == 0 {
		return false
	}
	var nodeParams AWGParams
	if err := json.Unmarshal(node.AWGClientParams, &nodeParams); err != nil {
		return false
	}
	nodeHash := ParamsHash(&nodeParams)
	if nodeHash == "" {
		return false
	}
	if peer.ParamsHash != "" {
		return peer.ParamsHash != nodeHash
	}
	return !rawConfMatchesNodeParams(peer.RawConf, &nodeParams)
}

func rawConfMatchesNodeParams(rawConf string, nodeParams *AWGParams) bool {
	ifaceKV, peerKV := parseClientConfSections(rawConf)
	if nodeParams.ServerPublicKey != "" {
		if strings.TrimSpace(peerKV["publickey"]) != strings.TrimSpace(nodeParams.ServerPublicKey) {
			return false
		}
	}
	if nodeParams.EndpointHost != "" && nodeParams.ListenPort > 0 {
		wantEP := net.JoinHostPort(strings.TrimSpace(nodeParams.EndpointHost), strconv.Itoa(nodeParams.ListenPort))
		if strings.TrimSpace(peerKV["endpoint"]) != wantEP {
			return false
		}
	}
	if nodeParams.MTU > 0 {
		if gotMTU := strings.TrimSpace(ifaceKV["mtu"]); gotMTU != "" && gotMTU != strconv.Itoa(nodeParams.MTU) {
			return false
		}
	}
	kvs, err := orderedAWGParams(nodeParams)
	if err != nil {
		return false
	}
	for _, kv := range kvs {
		if strings.TrimSpace(ifaceKV[strings.ToLower(kv[0])]) != strings.TrimSpace(kv[1]) {
			return false
		}
	}
	return true
}

func parseClientConfSections(rawConf string) (ifaceKV, peerKV map[string]string) {
	ifaceKV = make(map[string]string, 24)
	peerKV = make(map[string]string, 8)
	section := ""
	for line := range strings.SplitSeq(rawConf, "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			section = strings.ToLower(strings.TrimSpace(t[1 : len(t)-1]))
			continue
		}
		k, v, ok := strings.Cut(t, "=")
		if !ok {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(k))
		val := strings.TrimSpace(v)
		switch section {
		case "interface":
			ifaceKV[key] = val
		case "peer":
			peerKV[key] = val
		}
	}
	return ifaceKV, peerKV
}

func nodePrimaryInterfaceName(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var cfg struct {
		Container  string `json:"container"`
		ConfigPath string `json:"config_path"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return ""
	}
	if cfg.Container != "" && cfg.Container != "host" {
		return cfg.Container
	}
	if p := strings.TrimSpace(cfg.ConfigPath); p != "" {
		base := strings.TrimSuffix(path.Base(p), ".conf")
		if base != "" && base != "." && base != "/" {
			return base
		}
	}
	return ""
}

// HasIOSDoubleDash detects Base64url "--" which iOS/macOS smart punctuation can corrupt on paste.
func HasIOSDoubleDash(vpnURI string) bool {
	return strings.Contains(vpnURI, "--")
}

// FitsSingleQR reports whether vpnURI fits within a single QR v40 binary payload (ADR-0009).
func FitsSingleQR(vpnURI string) bool {
	return vpnURI != "" && len(vpnURI) <= MaxSingleQRBytes
}
