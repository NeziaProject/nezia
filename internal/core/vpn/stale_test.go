// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"encoding/json"
	"testing"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

func TestIsPeerConfigStale(t *testing.T) {
	t.Parallel()

	nodeParams := json.RawMessage(`{
		"endpoint_host": "198.51.100.10",
		"listen_port": 45921,
		"server_public_key": "serverPubKeyBase64==",
		"mtu": 1340,
		"dns1": "10.200.40.1",
		"dns2": "1.1.1.1",
		"Jc": "10",
		"Jmin": "21",
		"Jmax": "1136",
		"S1": "41",
		"HeaderProtectionKey": "hpkValue=="
	}`)
	node := &domain.Node{
		ID:              "n1",
		AWGServerConfig: json.RawMessage(`{"container":"host","config_path":"/etc/amnezia/amneziawg/awg-clients.conf"}`),
		AWGClientParams: nodeParams,
	}
	_, currentHash := NodeParamsHash(nodeParams)

	matchingConf := `[Interface]
PrivateKey = testPrivKey
Address = 10.200.40.6/32
DNS = $PRIMARY_DNS, $SECONDARY_DNS
MTU = 1340
Jc = 10
Jmin = 21
Jmax = 1136
S1 = 41
HeaderProtectionKey = hpkValue==

[Peer]
PublicKey = serverPubKeyBase64==
Endpoint = 198.51.100.10:45921
AllowedIPs = 0.0.0.0/0
`
	driftedConf := `[Interface]
PrivateKey = testPrivKey
MTU = 1340
Jc = 8
Jmin = 21
Jmax = 1136
S1 = 41
HeaderProtectionKey = hpkValue==

[Peer]
PublicKey = serverPubKeyBase64==
Endpoint = 198.51.100.10:45921
`

	tests := []struct {
		name string
		peer *domain.Peer
		want bool
	}{
		{
			name: "migrated_v1_peer_empty_hash_matching_raw_conf",
			peer: &domain.Peer{
				Protocol:      domain.ProtocolAWG,
				Status:        domain.PeerStatusActive,
				Origin:        domain.PeerOriginManaged,
				DeviceType:    domain.DeviceStandard,
				InterfaceName: "awg-clients",
				ParamsHash:    "",
				RawConf:       matchingConf,
			},
			want: false,
		},
		{
			name: "migrated_v1_peer_empty_hash_drifted_raw_conf",
			peer: &domain.Peer{
				Protocol:      domain.ProtocolAWG,
				Status:        domain.PeerStatusActive,
				Origin:        domain.PeerOriginManaged,
				DeviceType:    domain.DeviceStandard,
				InterfaceName: "awg-clients",
				ParamsHash:    "",
				RawConf:       driftedConf,
			},
			want: true,
		},
		{
			name: "managed_peer_matching_hash",
			peer: &domain.Peer{
				Protocol:      domain.ProtocolAWG,
				Status:        domain.PeerStatusActive,
				Origin:        domain.PeerOriginManaged,
				DeviceType:    domain.DeviceStandard,
				InterfaceName: "awg-clients",
				ParamsHash:    currentHash,
				RawConf:       matchingConf,
			},
			want: false,
		},
		{
			name: "managed_peer_mismatched_hash",
			peer: &domain.Peer{
				Protocol:      domain.ProtocolAWG,
				Status:        domain.PeerStatusActive,
				Origin:        domain.PeerOriginManaged,
				DeviceType:    domain.DeviceStandard,
				InterfaceName: "awg-clients",
				ParamsHash:    "0000000000000000",
				RawConf:       matchingConf,
			},
			want: true,
		},
		{
			name: "adopted_peer_without_conf_never_stale",
			peer: &domain.Peer{
				Protocol:      domain.ProtocolAWG,
				Status:        domain.PeerStatusActive,
				Origin:        domain.PeerOriginAdopted,
				DeviceType:    domain.DeviceStandard,
				InterfaceName: "awg-clients",
				ParamsHash:    "",
				RawConf:       "",
			},
			want: false,
		},
		{
			name: "infra_peer_never_stale",
			peer: &domain.Peer{
				Protocol:      domain.ProtocolAWG,
				Status:        domain.PeerStatusActive,
				Origin:        domain.PeerOriginManaged,
				DeviceType:    domain.DeviceInfra,
				InterfaceName: "awg-clients",
				ParamsHash:    "0000000000000000",
				RawConf:       driftedConf,
			},
			want: false,
		},
		{
			name: "secondary_interface_peer_not_compared_to_primary",
			peer: &domain.Peer{
				Protocol:      domain.ProtocolAWG,
				Status:        domain.PeerStatusActive,
				Origin:        domain.PeerOriginManaged,
				DeviceType:    domain.DeviceStandard,
				InterfaceName: "awg-roam",
				ParamsHash:    "0000000000000000",
				RawConf:       driftedConf,
			},
			want: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := IsPeerConfigStale(tc.peer, node); got != tc.want {
				t.Fatalf("IsPeerConfigStale() = %v, want %v", got, tc.want)
			}
		})
	}
}
