// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package uplink manages Multi-Exit backbone WireGuard/AmneziaWG tunnels (Table = off),
// Linux policy routing (ip rule fwmark -> table 100 + blackhole kill-switch),
// on-host Curve25519 key generation, and hysteresis failover watchdog (F-04).
package uplink

import (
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

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

const defaultAWGConfDir = "/etc/amnezia/amneziawg"

type awgClientParams struct {
	Jc                     int    `json:"jc"`
	Jmin                   int    `json:"jmin"`
	Jmax                   int    `json:"jmax"`
	S1                     int    `json:"s1"`
	S2                     int    `json:"s2"`
	S3                     int    `json:"s3"`
	S4                     int    `json:"s4"`
	H1                     string `json:"h1"`
	H2                     string `json:"h2"`
	H3                     string `json:"h3"`
	H4                     string `json:"h4"`
	I1                     string `json:"i1"`
	I2                     string `json:"i2"`
	I3                     string `json:"i3"`
	I4                     string `json:"i4"`
	I5                     string `json:"i5"`
	HeaderProtectionKey    string `json:"header_protection_key"`
	ContentPaddingAddition int    `json:"content_padding_addition"`
	MTU                    int    `json:"mtu"`
}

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

	rendered := renderUplinkAWGConf(spec, privKey)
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

func renderUplinkAWGConf(spec *agentv1.UplinkSpec, privKey string) string {
	var p awgClientParams
	if len(spec.AWGParams) > 0 {
		_ = json.Unmarshal(spec.AWGParams, &p)
	}
	mtu := p.MTU
	if mtu <= 0 {
		mtu = 1340
	}
	var b strings.Builder
	b.WriteString("[Interface]\n")
	fmt.Fprintf(&b, "PrivateKey = %s\n", privKey)
	fmt.Fprintf(&b, "Address = %s\n", strings.TrimSpace(spec.AssignedIP))
	fmt.Fprintf(&b, "MTU = %d\n", mtu)
	b.WriteString("Table = off\n")
	writeOptInt(&b, "Jc", p.Jc)
	writeOptInt(&b, "Jmin", p.Jmin)
	writeOptInt(&b, "Jmax", p.Jmax)
	writeOptInt(&b, "S1", p.S1)
	writeOptInt(&b, "S2", p.S2)
	writeOptInt(&b, "S3", p.S3)
	writeOptInt(&b, "S4", p.S4)
	writeOptStr(&b, "H1", p.H1)
	writeOptStr(&b, "H2", p.H2)
	writeOptStr(&b, "H3", p.H3)
	writeOptStr(&b, "H4", p.H4)
	writeOptStr(&b, "I1", p.I1)
	writeOptStr(&b, "I2", p.I2)
	writeOptStr(&b, "I3", p.I3)
	writeOptStr(&b, "I4", p.I4)
	writeOptStr(&b, "I5", p.I5)
	writeOptStr(&b, "HeaderProtectionKey", p.HeaderProtectionKey)
	writeOptInt(&b, "ContentPaddingAddition", p.ContentPaddingAddition)
	b.WriteString("\n[Peer]\n")
	fmt.Fprintf(&b, "PublicKey = %s\n", strings.TrimSpace(spec.ExitPublicKey))
	if psk := strings.TrimSpace(spec.PresharedKey); psk != "" {
		fmt.Fprintf(&b, "PresharedKey = %s\n", psk)
	}
	fmt.Fprintf(&b, "Endpoint = %s\n", strings.TrimSpace(spec.ExitEndpoint))
	b.WriteString("AllowedIPs = 0.0.0.0/0, ::/0\n")
	b.WriteString("PersistentKeepalive = 25\n")
	return b.String()
}

func writeOptInt(b *strings.Builder, k string, v int) {
	if v > 0 {
		fmt.Fprintf(b, "%s = %s\n", k, strconv.Itoa(v))
	}
}

func writeOptStr(b *strings.Builder, k, v string) {
	if s := strings.TrimSpace(v); s != "" {
		fmt.Fprintf(b, "%s = %s\n", k, s)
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
