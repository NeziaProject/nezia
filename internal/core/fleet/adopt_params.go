// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"encoding/json"
	"net"
	"path"
	"strconv"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

func buildXrayServerConfig(host string, inst *AdoptedInstanceInput) json.RawMessage {
	proto := strings.TrimSpace(inst.Version)
	if proto == "" {
		proto = "vless"
	}
	flow := strings.TrimSpace(inst.Interface["flow"])
	if flow == "" && proto == "vless" {
		flow = "xtls-rprx-vision"
	}
	cfg := vpn.XrayClientParams{
		Container:    inst.Container,
		ConfigPath:   inst.ConfigPath,
		InboundTag:   strings.TrimSpace(inst.Interface["inbound_tag"]),
		Protocol:     proto,
		EndpointHost: host,
		ListenPort:   inst.ListenPort,
		PublicKey:    strings.TrimSpace(inst.ServerPubKey),
		SNI:          strings.TrimSpace(inst.Interface["sni"]),
		ShortID:      strings.TrimSpace(inst.Interface["short_id"]),
		Flow:         flow,
		Fingerprint:  "chrome",
	}
	raw, _ := json.Marshal(cfg)
	return raw
}

func adoptedInterfaceName(inst *AdoptedInstanceInput) string {
	if inst.Container != "" && inst.Container != "host" {
		return inst.Container
	}
	if strings.TrimSpace(inst.ConfigPath) != "" {
		base := strings.TrimSuffix(path.Base(inst.ConfigPath), ".conf")
		if base != "" && base != "." && base != "/" {
			return base
		}
	}
	return "awg0"
}

func isModernAWG31(inst *AdoptedInstanceInput) bool {
	return inst != nil && strings.TrimSpace(inst.Interface["HeaderProtectionKey"]) != ""
}

func classifyAdoptedMode(inst *AdoptedInstanceInput) string {
	if defaultProto(inst.Protocol) == "xray" {
		return "xray-reality"
	}
	if isModernAWG31(inst) {
		return "3.1-mode-a"
	}
	for _, k := range []string{"ContentPaddingAddition", "RekeyAfterTime", "RandomTrailers", "DisableCookies"} {
		if strings.TrimSpace(inst.Interface[k]) != "" {
			return "3.1-mode-b"
		}
	}
	if strings.TrimSpace(inst.Interface["S3"]) != "" || strings.TrimSpace(inst.Interface["S4"]) != "" {
		return "2.0"
	}
	if strings.TrimSpace(inst.Interface["I1"]) != "" {
		return "1.5"
	}
	return "1.0"
}

func nodeHasModernAWG(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var p vpn.AWGParams
	return json.Unmarshal(raw, &p) == nil && strings.TrimSpace(p.HeaderProtectionKey) != ""
}

func buildInterfaceClientMeta(host string, inst *AdoptedInstanceInput, isPrimary, nodeSafeMerge bool, existing json.RawMessage) json.RawMessage {
	meta := buildClientParams(host, inst)
	meta["protocol_mode"] = classifyAdoptedMode(inst)
	meta["version"] = inst.Version
	meta["tool"] = inst.Tool
	if len(inst.Interface) > 0 {
		meta["server_interface"] = inst.Interface
	}
	prevMode, prevRole := ReadInterfaceMeta(existing)
	if prevMode == "" {
		prevMode = defaultManageMode(adoptedInterfaceName(inst), inst, isPrimary, nodeSafeMerge)
	}
	if prevRole == "" {
		prevRole = defaultNetworkRole(adoptedInterfaceName(inst), inst)
	}
	meta["manage_mode"] = prevMode
	meta["network_role"] = prevRole
	raw, _ := json.Marshal(meta)
	return raw
}

func applyAdoptedNodeConfigs(node *domain.Node, primaryAWG, primaryXray *AdoptedInstanceInput) {
	host := extractHost(node.Endpoint)
	if primaryAWG != nil {
		upgradedToModern := !nodeHasModernAWG(node.AWGClientParams) && isModernAWG31(primaryAWG)
		refreshModern := isModernAWG31(primaryAWG) && nodeHasModernAWG(node.AWGClientParams)
		if len(node.AWGServerConfig) == 0 || upgradedToModern || refreshModern {
			srvCfg, _ := json.Marshal(map[string]any{
				"version":     primaryAWG.Version,
				"tool":        primaryAWG.Tool,
				"container":   primaryAWG.Container,
				"config_path": primaryAWG.ConfigPath,
				"listen_port": primaryAWG.ListenPort,
				"interface":   primaryAWG.Interface,
			})
			node.AWGServerConfig = srvCfg
		}
		if (len(node.AWGClientParams) == 0 || upgradedToModern || refreshModern) && primaryAWG.ServerPubKey != "" {
			params := buildClientParams(host, primaryAWG)
			preserveClientOverrides(params, node.AWGClientParams)
			node.AWGClientParams, _ = json.Marshal(params)
		}
		if (upgradedToModern || refreshModern) && host != "" && primaryAWG.ListenPort > 0 {
			node.Endpoint = net.JoinHostPort(host, strconv.Itoa(primaryAWG.ListenPort))
		}
	}
	if primaryXray != nil && len(node.XrayServerConfig) == 0 {
		node.XrayServerConfig = buildXrayServerConfig(host, primaryXray)
	}
}

func primaryAWGInterfaceName(raw json.RawMessage) string {
	var cfg struct {
		Container  string `json:"container"`
		ConfigPath string `json:"config_path"`
	}
	if json.Unmarshal(raw, &cfg) != nil {
		return "awg0"
	}
	if cfg.Container != "" && cfg.Container != "host" {
		return cfg.Container
	}
	if strings.TrimSpace(cfg.ConfigPath) != "" {
		base := strings.TrimSuffix(path.Base(cfg.ConfigPath), ".conf")
		if base != "" && base != "." && base != "/" {
			return base
		}
	}
	return "awg0"
}

func classifyAdoptedDeviceType(role domain.NodeRole, allowedIPs string) domain.DeviceType {
	if role == domain.NodeRoleExit || role == domain.NodeRoleRelay {
		return domain.DeviceInfra
	}
	for part := range strings.SplitSeq(allowedIPs, ",") {
		p := strings.TrimSpace(part)
		if p != "" && !strings.HasSuffix(p, "/32") && !strings.HasSuffix(p, "/128") {
			return domain.DeviceInfra
		}
	}
	return domain.DeviceStandard
}

func defaultProto(p string) string {
	if p == "xray" {
		return "xray"
	}
	return "awg"
}

func defaultEngine(e string) string {
	if e == "" {
		return "kernel"
	}
	return e
}
