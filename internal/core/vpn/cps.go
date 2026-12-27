// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math/big"
	"regexp"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

// CPSPreset names a built-in RFC-compliant AmneziaWG Custom Protocol Signature preset.
type CPSPreset string

// Supported built-in CPS mimicry presets for AmneziaWG I1.
const (
	CPSPresetQUIC CPSPreset = "quic"
	CPSPresetDTLS CPSPreset = "dtls"
	CPSPresetDNS  CPSPreset = "dns"
	CPSPresetSTUN CPSPreset = "stun"
)

// DefaultCPSSNIPool is a neutral global HTTP/3 SNI pool avoiding single-domain fingerprints.
var DefaultCPSSNIPool = []string{
	"cloudflare.com",
	"www.microsoft.com",
	"www.apple.com",
	"cdn.jsdelivr.net",
	"www.mozilla.org",
}

// CPSResult holds a freshly generated AmneziaWG I1 CPS packet string and metadata.
type CPSResult struct {
	I1      string    `json:"i1"`
	Preset  CPSPreset `json:"preset"`
	SNI     string    `json:"sni,omitempty"`
	Bytes   int       `json:"bytes"`
	Warning string    `json:"warning,omitempty"`
}

var (
	reCPSSNI        = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$`)
	russianSNIExact = []string{"ya.ru", "vk.com", "dzen.ru", "ok.ru", "mail.ru", "gosuslugi.ru", "yandex.ru"}
)

// PickRandomCPSSNI selects a cryptographically random SNI from DefaultCPSSNIPool.
func PickRandomCPSSNI() string {
	n, err := rand.Int(rand.Reader, big.NewInt(int64(len(DefaultCPSSNIPool))))
	if err != nil {
		return DefaultCPSSNIPool[0]
	}
	return DefaultCPSSNIPool[n.Int64()]
}

// IsRussianSNI reports whether host is a Russian domestic domain risky as SNI on foreign VDS nodes.
func IsRussianSNI(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if h == "" {
		return false
	}
	if strings.HasSuffix(h, ".ru") || strings.HasSuffix(h, ".рф") || strings.HasSuffix(h, ".xn--p1ai") {
		return true
	}
	for _, dom := range russianSNIExact {
		if h == dom || strings.HasSuffix(h, "."+dom) {
			return true
		}
	}
	return false
}

// RecommendCPSPresetForPort aligns CPS mimicry with the UDP listen port (UDP 443 -> QUIC, high random ports -> DTLS).
func RecommendCPSPresetForPort(port int) CPSPreset {
	if port == 443 {
		return CPSPresetQUIC
	}
	return CPSPresetDTLS
}

// GenerateCPS builds a fresh, offline, RFC-valid AmneziaWG CPS I1 signature string.
func GenerateCPS(presetRaw, sniRaw string) (*CPSResult, error) {
	preset := CPSPreset(strings.ToLower(strings.TrimSpace(presetRaw)))
	if preset == "" {
		preset = CPSPresetQUIC
	}
	sni := strings.ToLower(strings.TrimSpace(sniRaw))
	if sni == "" {
		sni = PickRandomCPSSNI()
	}
	if len(sni) > 253 || !reCPSSNI.MatchString(sni) {
		return nil, fmt.Errorf("%w: invalid SNI hostname %q", domain.ErrInvalidInput, sniRaw)
	}

	var (
		res *CPSResult
		err error
	)
	switch preset {
	case CPSPresetQUIC:
		res, err = generateQUICInitialCPS(sni)
	case CPSPresetDTLS:
		res = generateDTLSClientHelloCPS(sni)
	case CPSPresetDNS:
		res, err = generateDNSQueryCPS(sni)
	case CPSPresetSTUN:
		res = &CPSResult{
			I1:     "<b 0x000100002112a442><r 12>",
			Preset: CPSPresetSTUN,
			Bytes:  20,
		}
	default:
		return nil, fmt.Errorf("%w: unsupported CPS preset %q (want quic|dtls|dns|stun)", domain.ErrInvalidInput, presetRaw)
	}
	if err != nil {
		return nil, err
	}
	if preset != CPSPresetSTUN && IsRussianSNI(sni) {
		res.Warning = fmt.Sprintf("SNI %q is a domestic Russian domain — avoid using it on foreign VDS nodes (use a neutral global HTTP/3 domain instead)", sni)
	}
	if _, err := ValidateI1Signature(res.I1); err != nil {
		return nil, fmt.Errorf("validate generated CPS: %w", err)
	}
	return res, nil
}

func generateDTLSClientHelloCPS(sni string) *CPSResult {
	// Build realistic RFC 6347 DTLS 1.2 ClientHello extensions so the static hex payload
	// is always >= 104 bytes (passing audit.LintAWGInterface >= 100 B check while fitting 1 QR, P2-1).
	var exts []byte
	exts = appendTLSExt(exts, 0x0000, buildSNIExt(sni))                                                   // server_name
	exts = appendTLSExt(exts, 0x000a, []byte{0x00, 0x08, 0x00, 0x1d, 0x00, 0x17, 0x00, 0x18, 0x00, 0x19}) // supported_groups
	exts = appendTLSExt(exts, 0x000b, []byte{0x01, 0x00})                                                 // ec_point_formats (uncompressed)
	exts = appendTLSExt(exts, 0x000d, []byte{                                                             // signature_algorithms
		0x00, 0x10,
		0x04, 0x03, 0x05, 0x03, 0x06, 0x03,
		0x08, 0x04, 0x08, 0x05, 0x08, 0x06,
		0x04, 0x01, 0x05, 0x01,
	})
	exts = appendTLSExt(exts, 0x0017, nil)          // extended_master_secret
	exts = appendTLSExt(exts, 0x0023, nil)          // session_ticket
	exts = appendTLSExt(exts, 0xff01, []byte{0x00}) // renegotiation_info

	ciphers := []byte{
		0xc0, 0x2b, // TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256
		0xc0, 0x2f, // TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256
		0xcc, 0xa9, // TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305_SHA256
		0xcc, 0xa8, // TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305_SHA256
		0xc0, 0x2c, // TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384
		0xc0, 0x30, // TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384
	}
	// Pad via RFC 7685 TLS padding extension (0x0015) if a very short SNI keeps tail < 108 bytes.
	baseTailLen := 2 + 2 + len(ciphers) + 2 + 2 + len(exts)
	if baseTailLen < 108 {
		padLen := max(108-baseTailLen-4, 4)
		exts = appendTLSExt(exts, 0x0015, make([]byte, padLen))
	}

	tail := make([]byte, 0, 8+len(ciphers)+len(exts))
	// session_id=0, cookie=0, cipher_suites, null compression, extensions.
	tail = append(tail, 0x00, 0x00)
	tail = binary.BigEndian.AppendUint16(tail, uint16(len(ciphers))) //nolint:gosec // fixed 12-byte cipher suite list
	tail = append(tail, ciphers...)
	tail = append(tail, 0x01, 0x00)
	tail = binary.BigEndian.AppendUint16(tail, uint16(len(exts))) //nolint:gosec // DTLS ClientHello extensions < 512 bytes
	tail = append(tail, exts...)

	chLen := 2 + 32 + len(tail)
	hsLen := 12 + chLen
	lenB2, lenB1, lenB0 := byte((chLen>>16)&0xff), byte((chLen>>8)&0xff), byte(chLen&0xff) //nolint:gosec // DTLS ClientHello < 1 KiB

	head := make([]byte, 0, 27)
	// DTLS 1.2 Handshake record (epoch=0, seq=0).
	head = append(head, 0x16, 0xfe, 0xfd, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00)
	head = binary.BigEndian.AppendUint16(head, uint16(hsLen)) //nolint:gosec // DTLS record < 1 KiB
	// ClientHello header, msg_seq=0, frag_offset=0, frag_length, DTLS 1.2 client_version.
	head = append(head, 0x01, lenB2, lenB1, lenB0, 0x00, 0x00, 0x00, 0x00, 0x00, lenB2, lenB1, lenB0, 0xfe, 0xfd)

	i1 := fmt.Sprintf("<b 0x%s><r 32><b 0x%s>", hex.EncodeToString(head), hex.EncodeToString(tail))
	return &CPSResult{I1: i1, Preset: CPSPresetDTLS, SNI: sni, Bytes: len(head) + 32 + len(tail)}
}

func generateDNSQueryCPS(domainName string) (*CPSResult, error) {
	q := []byte{0x01, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00} // RD flag, QDCOUNT=1
	for label := range strings.SplitSeq(domainName, ".") {
		if label == "" || len(label) > 63 {
			return nil, fmt.Errorf("%w: invalid DNS label in %q", domain.ErrInvalidInput, domainName)
		}
		q = append(q, byte(len(label))) //nolint:gosec // DNS label length validated <= 63
		q = append(q, label...)
	}
	q = append(q, 0x00, 0x00, 0x01, 0x00, 0x01) // root label, QTYPE=A, QCLASS=IN
	return &CPSResult{
		I1:     "<r 2><b 0x" + hex.EncodeToString(q) + ">",
		Preset: CPSPresetDNS,
		SNI:    domainName,
		Bytes:  2 + len(q),
	}, nil
}

func buildSNIExt(sni string) []byte {
	n := len(sni)
	out := make([]byte, 0, 5+n)
	out = binary.BigEndian.AppendUint16(out, uint16(3+n)) //nolint:gosec // SNI validated <= 253 bytes
	out = append(out, 0x00)                               // host_name
	out = binary.BigEndian.AppendUint16(out, uint16(n))   //nolint:gosec // SNI validated <= 253 bytes
	return append(out, sni...)
}

func appendTLSExt(dst []byte, extType uint16, data []byte) []byte {
	dst = binary.BigEndian.AppendUint16(dst, extType)
	dst = binary.BigEndian.AppendUint16(dst, uint16(len(data))) //nolint:gosec // extension payload < 1 KiB
	return append(dst, data...)
}
