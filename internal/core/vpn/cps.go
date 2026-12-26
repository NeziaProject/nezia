// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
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

	defaultCPSSNI = "www.google.com"
)

// CPSResult holds a freshly generated AmneziaWG I1 CPS packet string and metadata.
type CPSResult struct {
	I1     string    `json:"i1"`
	Preset CPSPreset `json:"preset"`
	SNI    string    `json:"sni,omitempty"`
	Bytes  int       `json:"bytes"`
}

var reCPSSNI = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$`)

// GenerateCPS builds a fresh, offline, RFC-valid AmneziaWG CPS I1 signature string.
func GenerateCPS(presetRaw, sniRaw string) (*CPSResult, error) {
	preset := CPSPreset(strings.ToLower(strings.TrimSpace(presetRaw)))
	if preset == "" {
		preset = CPSPresetQUIC
	}
	sni := strings.ToLower(strings.TrimSpace(sniRaw))
	if sni == "" {
		sni = defaultCPSSNI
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
	if _, err := ValidateI1Signature(res.I1); err != nil {
		return nil, fmt.Errorf("validate generated CPS: %w", err)
	}
	return res, nil
}

func generateDTLSClientHelloCPS(sni string) *CPSResult {
	sniExt := appendTLSExt(nil, 0x0000, buildSNIExt(sni))
	tail := make([]byte, 0, 12+len(sniExt))
	// session_id=0, cookie=0, ECDHE-RSA/ECDSA-AES128-GCM, null compression.
	tail = append(tail, 0x00, 0x00, 0x00, 0x04, 0xc0, 0x2f, 0xc0, 0x2b, 0x01, 0x00)
	tail = binary.BigEndian.AppendUint16(tail, uint16(len(sniExt))) //nolint:gosec // SNI extension < 512 bytes
	tail = append(tail, sniExt...)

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
