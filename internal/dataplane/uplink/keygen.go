// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package uplink manages Multi-Exit backbone WireGuard/AmneziaWG tunnels (Table = off),
// Linux policy routing (ip rule fwmark -> table 100 + blackhole kill-switch),
// on-host Curve25519 key generation, and hysteresis failover watchdog (F-04).
package uplink

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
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
	if spec == nil || strings.TrimSpace(spec.Name) == "" {
		return "", false, errors.New("uplink spec requires interface name")
	}
	if confDir == "" {
		confDir = defaultAWGConfDir
	}
	confPath := filepath.Join(confDir, spec.Name+".conf")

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
	fmt.Fprintf(&b, "Address = %s\n", strings.TrimSpace(spec.AssignedIP))
	fmt.Fprintf(&b, "MTU = %d\n", mtu)
	b.WriteString("Table = off\n")
	for _, k := range vpn.OrderedServerAWGParamKeys() {
		if v := strings.TrimSpace(params[k]); v != "" {
			fmt.Fprintf(&b, "%s = %s\n", k, v)
		}
	}
	b.WriteString("\n[Peer]\n")
	fmt.Fprintf(&b, "PublicKey = %s\n", strings.TrimSpace(spec.ExitPublicKey))
	if psk := strings.TrimSpace(spec.PresharedKey); psk != "" {
		fmt.Fprintf(&b, "PresharedKey = %s\n", psk)
	}
	fmt.Fprintf(&b, "Endpoint = %s\n", strings.TrimSpace(spec.ExitEndpoint))
	b.WriteString("AllowedIPs = 0.0.0.0/0, ::/0\n")
	b.WriteString("PersistentKeepalive = 25\n")
	return b.String(), nil
}

// parseUplinkAWGParams parses node_interfaces.client_params JSON where numeric/range fields
// may be JSON strings ("7", "0-63", "107-126") or numbers, using canonical AWG 3.1+ INI keys (P0-4).
func parseUplinkAWGParams(raw json.RawMessage) (params map[string]string, mtu int, err error) {
	params = make(map[string]string)
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return params, 0, nil
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var m map[string]any
	if decErr := dec.Decode(&m); decErr != nil {
		return nil, 0, decErr
	}
	canonicalByNorm := make(map[string]string, 26)
	for _, k := range vpn.OrderedServerAWGParamKeys() {
		canonicalByNorm[normalizeParamKey(k)] = k
	}
	for k, val := range m {
		s := stringifyJSONValue(val)
		if s == "" {
			continue
		}
		norm := normalizeParamKey(k)
		if norm == "mtu" {
			if n, convErr := strconv.Atoi(s); convErr == nil && n > 0 {
				mtu = n
			}
			continue
		}
		if canon, ok := canonicalByNorm[norm]; ok {
			params[canon] = s
		}
	}
	return params, mtu, nil
}

func normalizeParamKey(k string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(k), "_", ""))
}

func stringifyJSONValue(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case json.Number:
		return strings.TrimSpace(x.String())
	case bool:
		if x {
			return "on"
		}
		return ""
	default:
		return strings.TrimSpace(fmt.Sprint(x))
	}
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
