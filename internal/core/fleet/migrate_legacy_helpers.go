// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"encoding/json"
	"fmt"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

func extractAuditModes(raw json.RawMessage) map[string]string {
	out := make(map[string]string)
	if len(raw) == 0 {
		return out
	}
	var doc struct {
		Instances []struct {
			Name     string `json:"name"`
			Protocol string `json:"protocol"`
		} `json:"instances"`
	}
	if json.Unmarshal(raw, &doc) == nil {
		for _, inst := range doc.Instances {
			out[inst.Name] = inst.Protocol
		}
	}
	return out
}

func interfaceProtocolMode(ifc *domain.NodeInterface, auditModes map[string]string) string {
	var meta struct {
		ProtocolMode string `json:"protocol_mode"`
	}
	if len(ifc.ClientParams) > 0 && json.Unmarshal(ifc.ClientParams, &meta) == nil && meta.ProtocolMode != "" {
		return meta.ProtocolMode
	}
	if m := auditModes[ifc.Name]; m != "" {
		return m
	}
	return auditModes[ifc.ContainerName]
}

func buildLegacyDisableCmd(ifc *domain.NodeInterface) string {
	if ifc.ContainerName != "" && ifc.ContainerName != "host" {
		return fmt.Sprintf("docker stop %s && docker rm %s && systemctl restart nezia-agent", ifc.ContainerName, ifc.ContainerName)
	}
	return fmt.Sprintf("systemctl disable --now awg-quick@%s && mv /etc/amnezia/amneziawg/%s.conf /etc/amnezia/amneziawg/%s.conf.disabled && systemctl restart nezia-agent", ifc.Name, ifc.Name, ifc.Name)
}

func buildUpgradeShareText(lang, name, vpnURI string) string {
	if lang == "ru" {
		return fmt.Sprintf(
			"Мы обновили VPN до защищённого протокола AmneziaWG 3.1+ (%s).\n"+
				"Старый конфиг скоро будет отключён — пожалуйста, добавьте новый ключ:\n\n%s\n\n%s",
			name, vpnURI, vpn.FormatClientAppsShareText("ru"),
		)
	}
	return fmt.Sprintf(
		"We upgraded your VPN to secure AmneziaWG 3.1+ (%s).\n"+
			"The legacy config will be shut down soon — please import your new key:\n\n%s\n\n%s",
		name, vpnURI, vpn.FormatClientAppsShareText("en"),
	)
}
