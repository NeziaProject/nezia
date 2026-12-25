// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

func (s *Service) resolveAWGParams(ctx context.Context, node *domain.Node, ifaceName string) (vpn.AWGParams, json.RawMessage, error) {
	var p vpn.AWGParams
	raw := node.AWGClientParams
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &p)
	}
	if ifaces, err := s.Store.ListNodeInterfaces(ctx, node.ID); err == nil {
		for i := range ifaces {
			ni := &ifaces[i]
			if ni.Name != ifaceName {
				continue
			}
			mode, _ := ReadInterfaceMeta(ni.ClientParams)
			if mode == "readonly" {
				return p, nil, fmt.Errorf("%w: interface %s is read-only; switch it to Safe-Merge or Managed first", domain.ErrInvalidInput, ni.Name)
			}
			if len(ni.ClientParams) > 0 {
				var ip vpn.AWGParams
				if json.Unmarshal(ni.ClientParams, &ip) == nil && ip.ListenPort > 0 && ip.ServerPublicKey != "" {
					p = ip
					raw = ni.ClientParams
				}
			}
			if p.EndpointHost == "" {
				p.EndpointHost = extractHost(node.Endpoint)
			}
			if p.ListenPort == 0 && ni.ListenPort > 0 {
				p.ListenPort = ni.ListenPort
			}
			if p.ServerPublicKey == "" && ni.ServerPubKey != "" {
				p.ServerPublicKey = ni.ServerPubKey
			}
			if p.SubnetPrefix == "" && ni.SubnetPrefix != "" {
				p.SubnetPrefix = ni.SubnetPrefix
			}
			break
		}
	}
	if p.SubnetPrefix == "" {
		p.SubnetPrefix = "10.8.1"
	}
	return p, raw, nil
}

func (s *Service) resolveSplitTunnelCIDRs(ctx context.Context, nodeID, ifaceName, subnetPrefix, explicit string) (string, error) {
	if strings.TrimSpace(explicit) != "" {
		return vpn.ValidateRoutedCIDRs(explicit)
	}
	seen := make(map[string]bool)
	var cidrs []string
	add := func(c string) {
		c = strings.TrimSpace(c)
		if c != "" && !seen[c] {
			seen[c] = true
			cidrs = append(cidrs, c)
		}
	}
	if subnetPrefix != "" {
		add(subnetPrefix + ".0/24")
	}
	if pol := s.GetMeshPolicy(ctx, nodeID); pol != nil {
		for _, br := range pol.Bridges {
			if br.FromIface == ifaceName {
				for _, c := range br.DestCIDRs {
					add(c)
				}
			}
		}
	}
	if len(cidrs) == 0 {
		return "10.8.1.0/24", nil
	}
	return strings.Join(cidrs, ", "), nil
}
