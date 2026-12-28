// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"sort"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

// SettingFleetMTLSAddr persists the declarative Fleet mTLS bind address (e.g. ":8443") in SQLite (F-01).
const SettingFleetMTLSAddr = "fleet_mtls_addr"

// PortACL declares a Stealth Source-IP ACL for a single VPN/service port (F-02).
type PortACL struct {
	Protocol       string   `json:"protocol"` // "udp" | "tcp"
	Port           int      `json:"port"`
	InterfaceName  string   `json:"interface_name,omitempty"`
	AllowedSources []string `json:"allowed_sources"`
}

// PendingInterfaceACLKey stores an operator-supplied Stealth ACL for an interface being provisioned via setup-awg.
func PendingInterfaceACLKey(nodeID, ifaceName string) string {
	return "iface_pending_acl:" + nodeID + ":" + strings.TrimSpace(ifaceName)
}

func (s *Service) consumePendingInterfaceACL(ctx context.Context, nodeID, ifaceName string) []string {
	rawACL := s.settingValue(ctx, PendingInterfaceACLKey(nodeID, ifaceName))
	if rawACL == "" {
		return nil
	}
	var parsed []string
	_ = json.Unmarshal([]byte(rawACL), &parsed)
	_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: PendingInterfaceACLKey(nodeID, ifaceName), Value: ""})
	if len(parsed) == 0 {
		return nil
	}
	return parsed
}

// NormalizeAllowedSources validates, canonicalizes (bare IP -> /32 or /128), deduplicates, and sorts CIDRs.
func NormalizeAllowedSources(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return []string{}, nil
	}
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		s := strings.TrimSpace(entry)
		if s == "" {
			continue
		}
		var canonical string
		if pfx, err := netip.ParsePrefix(s); err == nil {
			canonical = pfx.Masked().String()
		} else if addr, aErr := netip.ParseAddr(s); aErr == nil {
			addr = addr.Unmap()
			bits := 128
			if addr.Is4() {
				bits = 32
			}
			canonical = netip.PrefixFrom(addr, bits).String()
		} else {
			return nil, fmt.Errorf("invalid allowed_sources CIDR/IP %q", s)
		}
		if !seen[canonical] {
			seen[canonical] = true
			out = append(out, canonical)
		}
	}
	sort.Strings(out)
	return out, nil
}

// AddAllowedSourceToInterface merges newCIDR into an interface's AllowedSources if it already has Stealth ACL active.
// Returns true if the interface was updated and the node's desired_generation was bumped.
func (s *Service) AddAllowedSourceToInterface(ctx context.Context, nodeID, ifaceName, rawIP string) (bool, error) {
	ifaces, err := s.Store.ListNodeInterfaces(ctx, nodeID)
	if err != nil {
		return false, err
	}
	var target *domain.NodeInterface
	for i := range ifaces {
		if ifaces[i].Name == ifaceName {
			target = &ifaces[i]
			break
		}
	}
	if target == nil || len(target.AllowedSources) == 0 {
		return false, nil
	}
	merged, err := NormalizeAllowedSources(append(append([]string(nil), target.AllowedSources...), rawIP))
	if err != nil {
		return false, err
	}
	if len(merged) == len(target.AllowedSources) {
		same := true
		for i := range merged {
			if merged[i] != target.AllowedSources[i] {
				same = false
				break
			}
		}
		if same {
			return false, nil
		}
	}
	target.AllowedSources = merged
	if upErr := s.Store.UpsertNodeInterface(ctx, target); upErr != nil {
		return false, upErr
	}
	_, err = s.Store.BumpNodeGeneration(ctx, nodeID)
	return true, err
}

func (s *Service) buildPortACLs(ctx context.Context, nodeID string, setupAWG *AWGSetupSpec) []PortACL {
	ifaces, err := s.Store.ListNodeInterfaces(ctx, nodeID)
	if err != nil {
		return nil
	}
	byPort := make(map[string]PortACL)
	for i := range ifaces {
		ni := &ifaces[i]
		if ni.ListenPort < 1 || ni.ListenPort > 65535 || len(ni.AllowedSources) == 0 {
			continue
		}
		norm, nErr := NormalizeAllowedSources(ni.AllowedSources)
		if nErr != nil || len(norm) == 0 {
			continue
		}
		proto := "udp"
		if ni.Protocol == domain.ProtocolXray {
			proto = "tcp"
		}
		key := fmt.Sprintf("%s:%d", proto, ni.ListenPort)
		byPort[key] = PortACL{
			Protocol:       proto,
			Port:           ni.ListenPort,
			InterfaceName:  ni.Name,
			AllowedSources: norm,
		}
	}
	if setupAWG != nil && setupAWG.ListenPort > 0 && setupAWG.InterfaceName != "" {
		if raw := s.settingValue(ctx, PendingInterfaceACLKey(nodeID, setupAWG.InterfaceName)); raw != "" {
			var pending []string
			if json.Unmarshal([]byte(raw), &pending) == nil && len(pending) > 0 {
				if norm, nErr := NormalizeAllowedSources(pending); nErr == nil && len(norm) > 0 {
					key := fmt.Sprintf("udp:%d", setupAWG.ListenPort)
					if _, exists := byPort[key]; !exists {
						byPort[key] = PortACL{
							Protocol:       "udp",
							Port:           setupAWG.ListenPort,
							InterfaceName:  setupAWG.InterfaceName,
							AllowedSources: norm,
						}
					}
				}
			}
		}
	}
	if len(byPort) == 0 {
		return nil
	}
	keys := make([]string, 0, len(byPort))
	for k := range byPort {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]PortACL, 0, len(keys))
	for _, k := range keys {
		out = append(out, byPort[k])
	}
	return out
}

// buildUntrustedVPNIfaces returns transit/backbone/uplink AWG interfaces (network_role=infra
// or F-04 uplinks) that must be excluded from blanket `iifname { "awg*", "wg*" } accept`
// in table inet nezia_input so transit peers cannot access host WebUI or SSH (N-2).
func (s *Service) buildUntrustedVPNIfaces(ctx context.Context, nodeID string, uplinks *UplinksPolicy) []string {
	seen := make(map[string]bool)
	if ifaces, err := s.Store.ListNodeInterfaces(ctx, nodeID); err == nil {
		for i := range ifaces {
			ni := &ifaces[i]
			if ni.Name == "" || ni.Protocol != domain.ProtocolAWG || len(ni.ClientParams) == 0 {
				continue
			}
			var meta struct {
				NetworkRole string `json:"network_role"`
			}
			if json.Unmarshal(ni.ClientParams, &meta) == nil && strings.EqualFold(strings.TrimSpace(meta.NetworkRole), "infra") {
				seen[ni.Name] = true
			}
		}
	}
	if uplinks != nil {
		for i := range uplinks.Uplinks {
			if name := strings.TrimSpace(uplinks.Uplinks[i].Name); name != "" {
				seen[name] = true
			}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
