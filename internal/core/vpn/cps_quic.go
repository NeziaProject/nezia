// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math/big"
)

const (
	// QUICInitialMinBytes is the RFC 9000 §14.1 minimum UDP datagram size for QUIC Initial packets.
	QUICInitialMinBytes = 1200
	// QUICInitialMaxBytes caps random QUIC Initial padding safely under 1280 IPv6/tunnel MTU.
	QUICInitialMaxBytes = 1248
)

var (
	quicV1InitSalt  = []byte{0x38, 0x76, 0x2c, 0xf7, 0xf5, 0x59, 0x34, 0xb3, 0x4d, 0x17, 0x9a, 0xe6, 0xa4, 0xc8, 0x0c, 0xad, 0xcc, 0xbb, 0x7f, 0x0a}
	quicCipherSuite = []byte{0x13, 0x01, 0x13, 0x02, 0x13, 0x03} // TLS_AES_128_GCM_SHA256, AES_256, CHACHA20
)

func generateQUICInitialCPS(sni string) (*CPSResult, error) {
	dcid := make([]byte, 8)
	scid := make([]byte, 8)
	if _, err := rand.Read(dcid); err != nil {
		return nil, fmt.Errorf("quic dcid: %w", err)
	}
	if _, err := rand.Read(scid); err != nil {
		return nil, fmt.Errorf("quic scid: %w", err)
	}
	clientHello, err := buildTLS13ClientHello(sni, scid)
	if err != nil {
		return nil, err
	}

	// Wrap TLS 1.3 ClientHello into TLS Handshake (0x01) + QUIC CRYPTO frame (0x06).
	hsLen := len(clientHello)
	hs := make([]byte, 4+hsLen)
	hs[0] = 0x01
	hs[1] = byte((hsLen >> 16) & 0xff) //nolint:gosec // ClientHello < 1 KiB
	hs[2] = byte((hsLen >> 8) & 0xff)  //nolint:gosec // ClientHello < 1 KiB
	hs[3] = byte(hsLen & 0xff)         //nolint:gosec // ClientHello < 1 KiB
	copy(hs[4:], clientHello)

	plain := make([]byte, 0, QUICInitialMaxBytes)
	plain = append(plain, 0x06, 0x00) // CRYPTO frame type=0x06, offset=0
	plain = appendQUICVarInt(plain, uint64(len(hs)))
	plain = append(plain, hs...)

	// Build QUIC v1 Initial Long Header prefix (RFC 9000 §17.2.2) with 4-byte PN = 1.
	const pnLen = 4
	const tagLen = 16
	hdrPrefix := make([]byte, 0, 24)
	hdrPrefix = append(hdrPrefix, 0xc3, 0x00, 0x00, 0x00, 0x01, byte(len(dcid))) //nolint:gosec // DCID is fixed 8 bytes
	hdrPrefix = append(hdrPrefix, dcid...)
	hdrPrefix = append(hdrPrefix, byte(len(scid))) //nolint:gosec // SCID is fixed 8 bytes
	hdrPrefix = append(hdrPrefix, scid...)
	hdrPrefix = append(hdrPrefix, 0x00) // Token len = 0

	// Pad plaintext with QUIC PADDING frames (0x00) to random 1200..1248 B total UDP payload (RFC 9000 §14.1).
	targetLen := QUICInitialMinBytes
	if span, rErr := rand.Int(rand.Reader, big.NewInt(QUICInitialMaxBytes-QUICInitialMinBytes+1)); rErr == nil {
		targetLen += int(span.Int64())
	}
	const lengthVarIntBytes = 2 // payloadLen in 1170..1230 always encodes in 2-byte QUIC varint
	overhead := len(hdrPrefix) + lengthVarIntBytes + pnLen + tagLen
	if need := targetLen - overhead - len(plain); need > 0 {
		plain = append(plain, make([]byte, need)...)
	}

	hdr := make([]byte, 0, len(hdrPrefix)+lengthVarIntBytes+pnLen)
	hdr = append(hdr, hdrPrefix...)
	hdr = appendQUICVarInt(hdr, uint64(pnLen+len(plain)+tagLen))
	pnOffset := len(hdr)
	hdr = append(hdr, 0x00, 0x00, 0x00, 0x01) // Packet Number = 1

	key, iv, hp, err := deriveQUICV1ClientInitialKeys(dcid)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("quic aes: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("quic gcm: %w", err)
	}
	nonce := make([]byte, 12)
	copy(nonce, iv)
	nonce[11] ^= 0x01 // XOR with PN=1

	ciphertext := gcm.Seal(nil, nonce, plain, hdr)

	// Apply RFC 9001 §5.4.1 Header Protection using AES-128-ECB over first 16 bytes of ciphertext.
	hpBlock, err := aes.NewCipher(hp)
	if err != nil {
		return nil, fmt.Errorf("quic hp aes: %w", err)
	}
	mask := make([]byte, 16)
	hpBlock.Encrypt(mask, ciphertext[:16])
	hdr[0] ^= mask[0] & 0x0f
	for i := range pnLen {
		hdr[pnOffset+i] ^= mask[1+i]
	}

	pkt := make([]byte, 0, len(hdr)+len(ciphertext))
	pkt = append(pkt, hdr...)
	pkt = append(pkt, ciphertext...)
	return &CPSResult{
		I1:     "<b 0x" + hex.EncodeToString(pkt) + ">",
		Preset: CPSPresetQUIC,
		SNI:    sni,
		Bytes:  len(pkt),
	}, nil
}

func deriveQUICV1ClientInitialKeys(dcid []byte) (key, iv, hp []byte, err error) {
	initialSecret, err := hkdf.Extract(sha256.New, dcid, quicV1InitSalt)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("quic hkdf extract: %w", err)
	}
	clientInit, err := hkdfExpandLabel(initialSecret, "client in", 32)
	if err != nil {
		return nil, nil, nil, err
	}
	key, err = hkdfExpandLabel(clientInit, "quic key", 16)
	if err != nil {
		return nil, nil, nil, err
	}
	iv, err = hkdfExpandLabel(clientInit, "quic iv", 12)
	if err != nil {
		return nil, nil, nil, err
	}
	hp, err = hkdfExpandLabel(clientInit, "quic hp", 16)
	if err != nil {
		return nil, nil, nil, err
	}
	return key, iv, hp, nil
}

func hkdfExpandLabel(secret []byte, label string, length int) ([]byte, error) {
	fullLabel := "tls13 " + label
	info := make([]byte, 0, 2+1+len(fullLabel)+1)
	info = binary.BigEndian.AppendUint16(info, uint16(length)) //nolint:gosec // TLS label lengths are small constants (12..32)
	info = append(info, byte(len(fullLabel)))                  //nolint:gosec // TLS label < 32 bytes
	info = append(info, fullLabel...)
	info = append(info, 0x00) // empty context
	return hkdf.Expand(sha256.New, secret, string(info), length)
}

func buildTLS13ClientHello(sni string, scid []byte) ([]byte, error) {
	rnd := make([]byte, 32)
	keyShare := make([]byte, 32)
	if _, err := rand.Read(rnd); err != nil {
		return nil, fmt.Errorf("tls random: %w", err)
	}
	if _, err := rand.Read(keyShare); err != nil {
		return nil, fmt.Errorf("tls key_share: %w", err)
	}

	var exts []byte
	exts = appendTLSExt(exts, 0x0000, buildSNIExt(sni))
	exts = appendTLSExt(exts, 0x0010, []byte{0x00, 0x03, 0x02, 'h', '3'})                              // ALPN: h3
	exts = appendTLSExt(exts, 0x002b, []byte{0x02, 0x03, 0x04})                                        // supported_versions: TLS 1.3
	exts = appendTLSExt(exts, 0x000a, []byte{0x00, 0x04, 0x00, 0x1d, 0x00, 0x17})                      // supported_groups: x25519, secp256r1
	exts = appendTLSExt(exts, 0x000d, []byte{0x00, 0x06, 0x04, 0x03, 0x08, 0x04, 0x04, 0x01})          // signature_algorithms
	exts = appendTLSExt(exts, 0x002d, []byte{0x01, 0x01})                                              // psk_key_exchange_modes: psk_dhe_ke
	exts = appendTLSExt(exts, 0x0033, append([]byte{0x00, 0x24, 0x00, 0x1d, 0x00, 0x20}, keyShare...)) // key_share x25519
	exts = appendTLSExt(exts, 0x0039, buildQUICTransportParams(scid))                                  // quic_transport_parameters (RFC 9000 §18.2)

	body := make([]byte, 0, 64+len(exts))
	body = append(body, 0x03, 0x03) // legacy_version TLS 1.2
	body = append(body, rnd...)
	body = append(body, 0x00)                                                // empty legacy_session_id
	body = binary.BigEndian.AppendUint16(body, uint16(len(quicCipherSuite))) //nolint:gosec // constant 6-byte slice
	body = append(body, quicCipherSuite...)
	body = append(body, 0x01, 0x00)                               // null legacy compression method
	body = binary.BigEndian.AppendUint16(body, uint16(len(exts))) //nolint:gosec // ClientHello extensions < 1 KiB
	body = append(body, exts...)
	return body, nil
}

func buildQUICTransportParams(scid []byte) []byte {
	var tp []byte
	tp = appendQUICTPVarInt(tp, 0x01, 30000)    // max_idle_timeout (30s)
	tp = appendQUICTPVarInt(tp, 0x03, 1472)     // max_udp_payload_size (1472)
	tp = appendQUICTPVarInt(tp, 0x04, 10485760) // initial_max_data (10 MiB)
	tp = appendQUICTPVarInt(tp, 0x05, 1048576)  // initial_max_stream_data_bidi_local
	tp = appendQUICTPVarInt(tp, 0x06, 1048576)  // initial_max_stream_data_bidi_remote
	tp = appendQUICTPVarInt(tp, 0x07, 1048576)  // initial_max_stream_data_uni
	tp = appendQUICTPVarInt(tp, 0x08, 100)      // initial_max_streams_bidi
	tp = appendQUICTPVarInt(tp, 0x09, 100)      // initial_max_streams_uni
	tp = appendQUICVarInt(tp, 0x0f)             // initial_source_connection_id (RFC 9000 §7.3)
	tp = appendQUICVarInt(tp, uint64(len(scid)))
	tp = append(tp, scid...)
	return tp
}

func appendQUICTPVarInt(dst []byte, id, val uint64) []byte {
	var enc []byte
	enc = appendQUICVarInt(enc, val)
	dst = appendQUICVarInt(dst, id)
	dst = appendQUICVarInt(dst, uint64(len(enc)))
	return append(dst, enc...)
}

func appendQUICVarInt(dst []byte, v uint64) []byte {
	switch {
	case v < 64:
		return append(dst, byte(v))
	case v < 16384:
		return binary.BigEndian.AppendUint16(dst, uint16(0x4000|v)) //nolint:gosec // bounded < 16384
	case v < 1073741824:
		return binary.BigEndian.AppendUint32(dst, uint32(0x80000000|v)) //nolint:gosec // bounded < 2^30
	default:
		return binary.BigEndian.AppendUint64(dst, 0xc000000000000000|v)
	}
}
