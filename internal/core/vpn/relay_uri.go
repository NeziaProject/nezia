// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

const maxDecompressedURISize = 256 * 1024 // 256 KiB zip-bomb guard

// RelayURIMode controls how L4 relay endpoints are written into vpn:// URIs (ADR-0010).
type RelayURIMode string

const (
	// RelayModeUniversal rewrites hostName/port/Endpoint AND sets cascade_endpoint/cascade_port
	// so 100% of clients (DefaultVPN, legacy AmneziaVPN, AmneziaWG) traverse the relay.
	RelayModeUniversal RelayURIMode = "universal"
	// RelayModeCascade preserves origin hostName/port while setting cascade_endpoint/cascade_port
	// (optimal for AmneziaVPN >= 5.1.1.10 and Amnis FailoverController).
	RelayModeCascade RelayURIMode = "cascade"
)

// DecodeAmneziaVPNURI safely decodes a vpn:// URI into its JSON map.
func DecodeAmneziaVPNURI(rawURI string) (map[string]any, error) {
	if !strings.HasPrefix(rawURI, "vpn://") {
		return nil, fmt.Errorf("%w: missing vpn:// scheme", domain.ErrInvalidInput)
	}
	encoded := strings.TrimSpace(strings.TrimPrefix(rawURI, "vpn://"))
	raw, err := decodeBase64Flexible(encoded)
	if err != nil {
		return nil, fmt.Errorf("%w: decode vpn base64: %w", domain.ErrInvalidInput, err)
	}
	if len(raw) < 6 {
		return nil, fmt.Errorf("%w: vpn payload too short", domain.ErrInvalidInput)
	}

	zdata := raw
	if len(raw) > 4 && raw[4] == 0x78 {
		zdata = raw[4:]
	}
	zr, err := zlib.NewReader(bytes.NewReader(zdata))
	if err != nil {
		return nil, fmt.Errorf("%w: zlib reader: %w", domain.ErrInvalidInput, err)
	}
	defer func() { _ = zr.Close() }()

	plain, err := io.ReadAll(io.LimitReader(zr, maxDecompressedURISize+1))
	if err != nil {
		return nil, fmt.Errorf("%w: decompress vpn uri: %w", domain.ErrInvalidInput, err)
	}
	if len(plain) > maxDecompressedURISize {
		return nil, fmt.Errorf("%w: vpn uri exceeds %d byte cap", domain.ErrInvalidInput, maxDecompressedURISize)
	}

	var out map[string]any
	dec := json.NewDecoder(bytes.NewReader(plain))
	dec.UseNumber()
	if err := dec.Decode(&out); err != nil {
		return nil, fmt.Errorf("%w: parse vpn json: %w", domain.ErrInvalidInput, err)
	}
	return out, nil
}

// ApplyRelayToConf rewrites the [Peer] Endpoint line in a WireGuard/AmneziaWG INI config.
func ApplyRelayToConf(rawConf, relayHost string, relayPort int) string {
	endpoint := net.JoinHostPort(strings.TrimSpace(relayHost), strconv.Itoa(relayPort))
	lines := strings.Split(rawConf, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "Endpoint") && strings.Contains(trimmed, "=") {
			k, _, _ := strings.Cut(trimmed, "=")
			if strings.TrimSpace(k) == "Endpoint" {
				lines[i] = "Endpoint = " + endpoint
			}
		}
	}
	return strings.Join(lines, "\n")
}

// ApplyRelayToVPNURI rewrites an Amnezia vpn:// URI in memory to route through relayHost:relayPort.
func ApplyRelayToVPNURI(rawURI, relayHost string, relayPort int, mode RelayURIMode) (string, error) {
	host := strings.TrimSpace(relayHost)
	if host == "" || relayPort < 1 || relayPort > 65535 {
		return "", fmt.Errorf("%w: invalid relay %q:%d", domain.ErrInvalidInput, relayHost, relayPort)
	}
	if mode != RelayModeUniversal && mode != RelayModeCascade {
		return "", fmt.Errorf("%w: unsupported relay mode %q", domain.ErrInvalidInput, mode)
	}

	env, err := DecodeAmneziaVPNURI(rawURI)
	if err != nil {
		return "", err
	}
	portStr := strconv.Itoa(relayPort)
	if mode == RelayModeUniversal {
		env["hostName"] = host
	}

	containers, ok := env["containers"].([]any)
	if !ok || len(containers) == 0 {
		return "", fmt.Errorf("%w: vpn uri has no containers", domain.ErrInvalidInput)
	}
	first, ok := containers[0].(map[string]any)
	if !ok {
		return "", fmt.Errorf("%w: malformed container entry", domain.ErrInvalidInput)
	}
	awgMap, ok := first["awg"].(map[string]any)
	if !ok {
		return "", fmt.Errorf("%w: container has no awg section", domain.ErrInvalidInput)
	}

	awgMap["cascade_endpoint"] = host
	awgMap["cascade_port"] = portStr
	if mode == RelayModeUniversal {
		awgMap["port"] = portStr
	}

	if rawLast, ok := awgMap["last_config"].(string); ok && strings.TrimSpace(rawLast) != "" {
		var lastMap map[string]any
		dec := json.NewDecoder(strings.NewReader(rawLast))
		dec.UseNumber()
		if err := dec.Decode(&lastMap); err == nil {
			lastMap["cascade_endpoint"] = host
			lastMap["cascade_port"] = portStr
			if mode == RelayModeUniversal {
				lastMap["hostName"] = host
				lastMap["port"] = relayPort
			}
			if confStr, ok := lastMap["config"].(string); ok && confStr != "" {
				lastMap["config"] = ApplyRelayToConf(confStr, host, relayPort)
			}
			if updated, err := json.Marshal(lastMap); err == nil {
				awgMap["last_config"] = string(updated)
			}
		}
	}

	return EncodeAmneziaVPNURI(env)
}

func decodeBase64Flexible(s string) ([]byte, error) {
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.URLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.StdEncoding.DecodeString(s)
}
