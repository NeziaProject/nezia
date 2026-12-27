// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/store"
	"github.com/NeziaProject/nezia/internal/core/vpn"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

type day1PeerInfo struct {
	PeerName string
	VPNURI   string
	ConfPath string
	Gateway  string
}

func provisionFirstAdminPeer(ctx context.Context, dataDir, nodeID, endpointHost string, plan *vpn.AWG31UpgradePlan) (*day1PeerInfo, error) {
	pubOut, err := exec.CommandContext(ctx, "awg", "show", plan.InterfaceName, "public-key").Output() //nolint:gosec // validated iface name
	if err != nil {
		return nil, fmt.Errorf("read server public key: %w", err)
	}
	serverPub := strings.TrimSpace(string(pubOut))
	if serverPub == "" {
		return nil, errors.New("empty server public key")
	}

	db, err := sqlite.Open(ctx, filepath.Join(dataDir, "nezia.db"))
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()

	if ensureErr := ensureDefaultOwnerAndIface(ctx, db, nodeID, endpointHost, serverPub, plan); ensureErr != nil {
		return nil, ensureErr
	}
	users, _, err := db.ListUsers(ctx, "", 5, 0)
	if err != nil || len(users) == 0 {
		return nil, fmt.Errorf("lookup default owner: %w", err)
	}
	kp, err := vpn.GenerateKeyPair()
	if err != nil {
		return nil, err
	}
	psk, err := vpn.GenerateSymmetricKey()
	if err != nil {
		return nil, err
	}
	clientIP := plan.SubnetPrefix + ".2/32"
	params := vpn.AWGParamsFromPlan(plan, endpointHost, serverPub)
	conf, err := vpn.RenderClientConf(params, kp.PrivateKey, psk, clientIP, false)
	if err != nil {
		return nil, err
	}
	uri, err := vpn.BuildAmneziaVPNURI(params, conf, kp.PrivateKey, psk, clientIP, "Nezia Admin")
	if err != nil {
		return nil, err
	}

	if pskFile, fErr := os.CreateTemp("", "nezia-psk-*"); fErr == nil {
		_, _ = pskFile.WriteString(psk + "\n")
		_ = pskFile.Close()
		defer func() { _ = os.Remove(pskFile.Name()) }()
		_ = exec.CommandContext(ctx, "awg", "set", plan.InterfaceName, "peer", kp.PublicKey, "preshared-key", pskFile.Name(), "allowed-ips", clientIP).Run() //nolint:gosec // validated args
		_ = exec.CommandContext(ctx, "awg-quick", "save", plan.InterfaceName).Run()                                                                          //nolint:gosec // validated iface
	}

	paramsRaw, _ := json.Marshal(params)
	protoProfile, paramsHash := vpn.NodeParamsHash(paramsRaw)
	peer := &domain.Peer{
		UserID:          users[0].ID,
		NodeID:          nodeID,
		InterfaceName:   plan.InterfaceName,
		Protocol:        domain.ProtocolAWG,
		ClientID:        kp.PublicKey,
		Name:            "Admin-1",
		Status:          domain.PeerStatusActive,
		DeviceType:      domain.DeviceStandard,
		PublicKey:       kp.PublicKey,
		PresharedKey:    psk,
		AllowedIPs:      clientIP,
		RawConf:         conf,
		VPNURI:          uri,
		ProtocolProfile: protoProfile,
		ParamsHash:      paramsHash,
	}
	if err := db.CreatePeer(ctx, peer); err != nil {
		return nil, err
	}
	confPath := "/root/nezia-admin.conf"
	_ = WriteFileAtomic(confPath, conf, 0o600)
	return &day1PeerInfo{
		PeerName: peer.Name,
		VPNURI:   uri,
		ConfPath: confPath,
		Gateway:  plan.SubnetPrefix + ".1",
	}, nil
}

func ensureDefaultOwnerAndIface(ctx context.Context, db store.Store, nodeID, endpointHost, serverPub string, plan *vpn.AWG31UpgradePlan) error {
	if users, _, err := db.ListUsers(ctx, "", 1, 0); err == nil && len(users) == 0 {
		_ = db.CreateUser(ctx, &domain.User{Username: "admin", FirstName: "Administrator", Language: "en", IsAdmin: true})
	}
	cpMap := map[string]any{
		"endpoint_host":     endpointHost,
		"listen_port":       plan.ListenPort,
		"server_public_key": serverPub,
		"subnet_prefix":     plan.SubnetPrefix,
		"mtu":               vpn.DefaultClientMTU,
		"protocol_mode":     "3.1-mode-a",
		"manage_mode":       "managed",
	}
	for k, v := range plan.Params {
		cpMap[k] = v
	}
	rawParams, _ := json.Marshal(cpMap)
	return db.UpsertNodeInterface(ctx, &domain.NodeInterface{
		NodeID:       nodeID,
		Name:         plan.InterfaceName,
		Protocol:     domain.ProtocolAWG,
		Engine:       domain.DataplaneEngine(plan.Engine),
		ConfigPath:   fmt.Sprintf("/etc/amnezia/amneziawg/%s.conf", plan.InterfaceName),
		ListenPort:   plan.ListenPort,
		ServerPubKey: serverPub,
		SubnetPrefix: plan.SubnetPrefix,
		ClientParams: rawParams,
		IsPrimary:    true,
	})
}
