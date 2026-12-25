// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

const (
	// MaxSingleQRBytes is the safe ceiling for single QR v40 binary capacity (ADR-0009).
	MaxSingleQRBytes = 2900
	// RouterDefaultMTU is the validated PMTU-safe MTU for Amnis routers (Keenetic/OpenWrt).
	RouterDefaultMTU = 1340
	// DefaultClientMTU is the standard AWG 3.1 client MTU.
	DefaultClientMTU = 1380
	// RouterKeepaliveSec is the recommended NAT keepalive for router tunnels.
	RouterKeepaliveSec = 25
)

// AWGParams holds public AmneziaWG 3.1+ Mode A server parameters used to render client artifacts.
type AWGParams struct {
	EndpointHost           string            `json:"endpoint_host"`
	ListenPort             int               `json:"listen_port"`
	ServerPublicKey        string            `json:"server_public_key"`
	SubnetPrefix           string            `json:"subnet_prefix"`
	ClientAllowedIPs       string            `json:"client_allowed_ips,omitempty"`
	MTU                    int               `json:"mtu,omitempty"`
	DNS1                   string            `json:"dns1,omitempty"`
	DNS2                   string            `json:"dns2,omitempty"`
	HeaderProtectionKey    string            `json:"HeaderProtectionKey,omitempty"`
	ContentPaddingAddition string            `json:"ContentPaddingAddition,omitempty"`
	RekeyAfterTime         string            `json:"RekeyAfterTime,omitempty"`
	RekeyTimeout           string            `json:"RekeyTimeout,omitempty"`
	RejectAfterTime        string            `json:"RejectAfterTime,omitempty"`
	KeepaliveTimeout       string            `json:"KeepaliveTimeout,omitempty"`
	MaxHandshakeAttempts   string            `json:"MaxHandshakeAttempts,omitempty"`
	RandomTrailers         string            `json:"RandomTrailers,omitempty"`
	DisableCookies         string            `json:"DisableCookies,omitempty"`
	Jc                     string            `json:"Jc,omitempty"`
	Jmin                   string            `json:"Jmin,omitempty"`
	Jmax                   string            `json:"Jmax,omitempty"`
	S1                     string            `json:"S1,omitempty"`
	S2                     string            `json:"S2,omitempty"`
	S3                     string            `json:"S3,omitempty"`
	S4                     string            `json:"S4,omitempty"`
	H1                     string            `json:"H1,omitempty"`
	H2                     string            `json:"H2,omitempty"`
	H3                     string            `json:"H3,omitempty"`
	H4                     string            `json:"H4,omitempty"`
	I1                     string            `json:"I1,omitempty"`
	I2                     string            `json:"I2,omitempty"`
	I3                     string            `json:"I3,omitempty"`
	I4                     string            `json:"I4,omitempty"`
	I5                     string            `json:"I5,omitempty"`
	ExtraParams            map[string]string `json:"extra_params,omitempty"`
}

// RenderClientConf produces an AmneziaWG INI config for a client or Amnis router.
func RenderClientConf(p *AWGParams, clientPriv, clientPSK, clientIP string, routerMode bool) (string, error) {
	if p.EndpointHost == "" || p.ListenPort < 1 || p.ListenPort > 65535 || p.ServerPublicKey == "" {
		return "", fmt.Errorf("%w: incomplete AWG server parameters", domain.ErrInvalidInput)
	}
	if _, err := SanitizeWGValue("PrivateKey", clientPriv); err != nil {
		return "", err
	}
	if _, err := SanitizeWGValue("Address", clientIP); err != nil {
		return "", err
	}

	mtu := p.MTU
	if routerMode {
		mtu = RouterDefaultMTU
	} else if mtu == 0 {
		mtu = DefaultClientMTU
	}
	dns1, dns2 := p.DNS1, p.DNS2
	if dns1 == "" {
		dns1 = "1.1.1.1"
	}
	if dns2 == "" {
		dns2 = "1.0.0.1"
	}

	var b strings.Builder
	b.WriteString("[Interface]\n")
	b.WriteString("PrivateKey = " + clientPriv + "\n")
	b.WriteString("Address = " + clientIP + "\n")
	b.WriteString("DNS = " + dns1 + ", " + dns2 + "\n")
	b.WriteString("MTU = " + strconv.Itoa(mtu) + "\n")

	obfs, err := orderedAWGParams(p)
	if err != nil {
		return "", err
	}
	for _, kv := range obfs {
		b.WriteString(kv[0] + " = " + kv[1] + "\n")
	}

	b.WriteString("\n[Peer]\n")
	b.WriteString("PublicKey = " + p.ServerPublicKey + "\n")
	if clientPSK != "" {
		if _, err := SanitizeWGValue("PresharedKey", clientPSK); err != nil {
			return "", err
		}
		b.WriteString("PresharedKey = " + clientPSK + "\n")
	}
	clientAllowed := strings.TrimSpace(p.ClientAllowedIPs)
	if clientAllowed == "" {
		clientAllowed = "0.0.0.0/0, ::/0"
	}
	b.WriteString("AllowedIPs = " + clientAllowed + "\n")
	b.WriteString("Endpoint = " + net.JoinHostPort(p.EndpointHost, strconv.Itoa(p.ListenPort)) + "\n")
	b.WriteString("PersistentKeepalive = " + strconv.Itoa(RouterKeepaliveSec) + "\n")
	return b.String(), nil
}

// BuildAmneziaVPNURI encodes an AmneziaWG 3.1+ profile into an AmneziaVPN/Amnis vpn:// URI.
func BuildAmneziaVPNURI(p *AWGParams, clientConf, clientPriv, clientPSK, clientIP, description string) (string, error) {
	dns1, dns2 := p.DNS1, p.DNS2
	if dns1 == "" {
		dns1 = "1.1.1.1"
	}
	if dns2 == "" {
		dns2 = "1.0.0.1"
	}
	portStr := strconv.Itoa(p.ListenPort)
	mtuStr := strconv.Itoa(p.MTU)
	if p.MTU == 0 {
		mtuStr = strconv.Itoa(DefaultClientMTU)
	}

	protoVer := awgURIProtocolVersion(p)
	containerName := "amnezia-awg2"
	if protoVer == "1.5" || protoVer == "" {
		containerName = "amnezia-awg"
	}

	allowedList := []string{"0.0.0.0/0", "::/0"}
	if custom := strings.TrimSpace(p.ClientAllowedIPs); custom != "" {
		allowedList = nil
		for part := range strings.SplitSeq(custom, ",") {
			if s := strings.TrimSpace(part); s != "" {
				allowedList = append(allowedList, s)
			}
		}
	}
	lastConfigMap := map[string]any{
		"config":                clientConf,
		"hostName":              p.EndpointHost,
		"port":                  p.ListenPort,
		"client_ip":             strings.SplitN(clientIP, "/", 2)[0],
		"client_priv_key":       clientPriv,
		"psk_key":               clientPSK,
		"server_pub_key":        p.ServerPublicKey,
		"mtu":                   mtuStr,
		"persistent_keep_alive": strconv.Itoa(RouterKeepaliveSec),
		"allowed_ips":           allowedList,
	}
	awgBlock := map[string]any{
		"port":            portStr,
		"transport_proto": "udp",
	}
	if protoVer != "" {
		awgBlock["protocol_version"] = protoVer
		lastConfigMap["protocol_version"] = protoVer
	}
	obfs, err := orderedAWGParams(p)
	if err != nil {
		return "", err
	}
	for _, kv := range obfs {
		awgBlock[kv[0]] = kv[1]
		lastConfigMap[kv[0]] = kv[1]
	}

	lastConfigJSON, err := json.Marshal(lastConfigMap)
	if err != nil {
		return "", fmt.Errorf("marshal last_config: %w", err)
	}
	awgBlock["last_config"] = string(lastConfigJSON)

	envelope := map[string]any{
		"containers": []map[string]any{
			{
				"container": containerName,
				"awg":       awgBlock,
			},
		},
		"defaultContainer": containerName,
		"description":      description,
		"dns1":             dns1,
		"dns2":             dns2,
		"hostName":         p.EndpointHost,
	}
	return EncodeAmneziaVPNURI(envelope)
}

func awgURIProtocolVersion(p *AWGParams) string {
	switch classifyAWGParams(p) {
	case "3.1-mode-a", "3.1-mode-b":
		return "3.1"
	case "2.0":
		return "2"
	case "1.5":
		return "1.5"
	default:
		return ""
	}
}

// EncodeAmneziaVPNURI serializes an Amnezia JSON envelope as vpn://<base64url(len4+zlib)>.
func EncodeAmneziaVPNURI(envelope map[string]any) (string, error) {
	plain, err := json.Marshal(envelope)
	if err != nil {
		return "", fmt.Errorf("marshal vpn envelope: %w", err)
	}
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	if _, err := zw.Write(plain); err != nil {
		return "", fmt.Errorf("zlib compress vpn uri: %w", err)
	}
	if err := zw.Close(); err != nil {
		return "", fmt.Errorf("zlib close vpn uri: %w", err)
	}

	framed := make([]byte, 4+zbuf.Len())
	binary.BigEndian.PutUint32(framed[:4], uint32(len(plain))) //nolint:gosec // JSON envelope is < 64 KiB
	copy(framed[4:], zbuf.Bytes())
	return "vpn://" + base64.RawURLEncoding.EncodeToString(framed), nil
}

// HasIOSDoubleDash detects Base64url "--" which iOS/macOS smart punctuation can corrupt on paste.
func HasIOSDoubleDash(vpnURI string) bool {
	return strings.Contains(vpnURI, "--")
}

// FitsSingleQR reports whether vpnURI fits within a single QR v40 binary payload (ADR-0009).
func FitsSingleQR(vpnURI string) bool {
	return vpnURI != "" && len(vpnURI) <= MaxSingleQRBytes
}
