// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"encoding/json"
	"net"
	"sort"
	"strconv"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

func formatVPNAccessURL(vpnAddr string) (webURL, ip string) {
	v := strings.TrimSpace(vpnAddr)
	if v == "" {
		return "", ""
	}
	host, port, err := net.SplitHostPort(v)
	if err != nil {
		host = v
		port = "443"
	}
	if host == "" {
		return "", ""
	}
	if port == "" || port == "443" {
		return "https://" + host, host
	}
	return "https://" + net.JoinHostPort(host, port), host
}

func buildSSHTunnelCommand(serverIP string, sshPort int, loopbackAddr string) string {
	host := strings.TrimSpace(serverIP)
	if host == "" {
		host = "<server-ip>"
	}
	lb := strings.TrimSpace(loopbackAddr)
	if lb == "" {
		lb = "127.0.0.1:8000"
	}
	_, lport, err := net.SplitHostPort(lb)
	if err != nil || lport == "" {
		lport = "8000"
	}
	if sshPort > 0 && sshPort != 22 {
		return "ssh -N -p " + strconv.Itoa(sshPort) + " -L " + lport + ":" + lb + " root@" + host
	}
	return "ssh -N -L " + lport + ":" + lb + " root@" + host
}

func (s *Server) detectCPAccessMeta(ctx context.Context) (vpnIfaces []string, sshPort int) {
	sshPort = 22
	cpID := s.cpOTANodeID(ctx)
	if cpID == "" {
		return nil, sshPort
	}
	if node, err := s.store.GetNodeByID(ctx, cpID); err == nil && node != nil && len(node.LastAudit) > 0 {
		var rep struct {
			System struct {
				SSHPort int `json:"ssh_port"`
			} `json:"system"`
		}
		if json.Unmarshal(node.LastAudit, &rep) == nil && rep.System.SSHPort > 0 {
			sshPort = rep.System.SSHPort
		}
	}
	ifaces, err := s.store.ListNodeInterfaces(ctx, cpID)
	if err != nil {
		return nil, sshPort
	}
	for i := range ifaces {
		ni := &ifaces[i]
		if ni.Name == "" || ni.Protocol != domain.ProtocolAWG {
			continue
		}
		var meta struct {
			NetworkRole string `json:"network_role"`
		}
		if len(ni.ClientParams) > 0 && json.Unmarshal(ni.ClientParams, &meta) == nil &&
			strings.EqualFold(strings.TrimSpace(meta.NetworkRole), "infra") {
			continue
		}
		vpnIfaces = append(vpnIfaces, ni.Name)
	}
	sort.Strings(vpnIfaces)
	return vpnIfaces, sshPort
}
