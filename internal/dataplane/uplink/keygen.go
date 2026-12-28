// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package uplink manages Multi-Exit backbone WireGuard/AmneziaWG tunnels (Table = off),
// Linux policy routing (ip rule fwmark -> table 100 + blackhole kill-switch),
// on-host Curve25519 key generation, and hysteresis failover watchdog (F-04).
package uplink

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/curve25519"

	"github.com/NeziaProject/nezia/internal/core/vpn"
	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

const defaultAWGConfDir = "/etc/amnezia/amneziawg"

// EnsureOnHostConfig writes/updates /etc/amnezia/amneziawg/<name>.conf (chmod 600, Table = off)
// using an existing local PrivateKey or generating a fresh Curve25519 keypair on-host (Zero-Trust).
// Returns the derived public key (private key NEVER leaves this host) and whether the config changed.
func EnsureOnHostConfig(confDir string, spec *agentv1.UplinkSpec) (pubKey string, changed bool, err error) {
	if spec == nil {
		return "", false, errors.New("uplink spec requires interface name")
	}
	name := strings.TrimSpace(spec.Name)
	if !reUplinkIface.MatchString(name) {
		return "", false, fmt.Errorf("invalid uplink interface name %q", spec.Name)
	}
	if confDir == "" {
		confDir = defaultAWGConfDir
	}
	confPath := filepath.Join(confDir, name+".conf")

	existingRaw, readErr := os.ReadFile(confPath) //nolint:gosec // validated uplink interface name inside fixed confDir
	if !spec.Managed {
		if readErr != nil {
			return "", false, nil
		}
		if priv := extractPrivateKey(string(existingRaw)); priv != "" {
			if pub, pErr := derivePublicKey(priv); pErr == nil {
				return pub, false, nil
			}
		}
		return "", false, nil
	}

	if strings.TrimSpace(spec.AssignedIP) == "" || strings.TrimSpace(spec.ExitEndpoint) == "" || strings.TrimSpace(spec.ExitPublicKey) == "" {
		return "", false, fmt.Errorf("managed uplink %s missing assigned_ip, exit_endpoint, or exit_public_key", spec.Name)
	}

	privKey := ""
	if readErr == nil {
		privKey = extractPrivateKey(string(existingRaw))
	}
	if privKey == "" {
		privKey, pubKey, err = generateKeyPair()
		if err != nil {
			return "", false, fmt.Errorf("generate on-host keypair for %s: %w", spec.Name, err)
		}
	} else {
		pubKey, err = derivePublicKey(privKey)
		if err != nil {
			return "", false, fmt.Errorf("derive public key for %s: %w", spec.Name, err)
		}
	}

	rendered, err := renderUplinkAWGConf(spec, privKey)
	if err != nil {
		return pubKey, false, err
	}
	if readErr == nil && string(existingRaw) == rendered {
		return pubKey, false, nil
	}
	if err := os.MkdirAll(confDir, 0o750); err != nil {
		return "", false, fmt.Errorf("mkdir %s: %w", confDir, err)
	}
	tmp := confPath + ".tmp"
	if err := os.WriteFile(tmp, []byte(rendered), 0o600); err != nil {
		return "", false, fmt.Errorf("write %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, confPath); err != nil {
		_ = os.Remove(tmp)
		return "", false, fmt.Errorf("rename %s: %w", confPath, err)
	}
	return pubKey, true, nil
}

func renderUplinkAWGConf(spec *agentv1.UplinkSpec, privKey string) (string, error) {
	assignedIP := strings.TrimSpace(spec.AssignedIP)
	exitPub := strings.TrimSpace(spec.ExitPublicKey)
	exitEP := strings.TrimSpace(spec.ExitEndpoint)
	psk := strings.TrimSpace(spec.PresharedKey)
	if hasUnsafeLineBreak(assignedIP) || hasUnsafeLineBreak(exitEP) || hasUnsafeLineBreak(exitPub) || hasUnsafeLineBreak(psk) {
		return "", fmt.Errorf("uplink %s contains invalid newline characters", spec.Name)
	}
	if !isValidWGKey(exitPub) {
		return "", fmt.Errorf("uplink %s has invalid exit_public_key", spec.Name)
	}
	if psk != "" && !isValidWGKey(psk) {
		return "", fmt.Errorf("uplink %s has invalid preshared_key", spec.Name)
	}
	params, mtu, err := parseUplinkAWGParams(spec.AWGParams)
	if err != nil {
		return "", fmt.Errorf("parse awg_params for %s: %w", spec.Name, err)
	}
	if mtu <= 0 {
		mtu = vpn.DefaultServerMTU
	}
	var b strings.Builder
	b.WriteString("[Interface]\n")
	fmt.Fprintf(&b, "PrivateKey = %s\n", privKey)
	fmt.Fprintf(&b, "Address = %s\n", assignedIP)
	fmt.Fprintf(&b, "MTU = %d\n", mtu)
	b.WriteString("Table = off\n")
	for _, k := range vpn.OrderedServerAWGParamKeys() {
		if v := strings.TrimSpace(params[k]); v != "" {
			if hasUnsafeLineBreak(v) {
				return "", fmt.Errorf("uplink %s param %s contains invalid newline", spec.Name, k)
			}
			fmt.Fprintf(&b, "%s = %s\n", k, v)
		}
	}
	b.WriteString("\n[Peer]\n")
	fmt.Fprintf(&b, "PublicKey = %s\n", exitPub)
	if psk != "" {
		fmt.Fprintf(&b, "PresharedKey = %s\n", psk)
	}
	fmt.Fprintf(&b, "Endpoint = %s\n", exitEP)
	b.WriteString("AllowedIPs = 0.0.0.0/0, ::/0\n")
	b.WriteString("PersistentKeepalive = 25\n")
	return b.String(), nil
}

func extractPrivateKey(conf string) string {
	for line := range strings.SplitSeq(conf, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(strings.ToLower(t), "[peer]") {
			break
		}
		k, v, ok := strings.Cut(t, "=")
		if ok && strings.EqualFold(strings.TrimSpace(k), "PrivateKey") {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func generateKeyPair() (privB64, pubB64 string, err error) {
	var priv [32]byte
	if _, err = rand.Read(priv[:]); err != nil {
		return "", "", err
	}
	priv[0] &= 248
	priv[31] = (priv[31] & 127) | 64
	pub, err := curve25519.X25519(priv[:], curve25519.Basepoint)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(priv[:]), base64.StdEncoding.EncodeToString(pub), nil
}

func derivePublicKey(privB64 string) (string, error) {
	priv, err := base64.StdEncoding.DecodeString(strings.TrimSpace(privB64))
	if err != nil || len(priv) != 32 {
		return "", errors.New("invalid WireGuard private key")
	}
	pub, err := curve25519.X25519(priv, curve25519.Basepoint)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(pub), nil
}
