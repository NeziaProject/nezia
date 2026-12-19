// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"crypto/rand"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

// XrayProtocol enumerates multi-protocol Xray inbound types (ADR-0007 §3).
type XrayProtocol string

// Supported Xray inbound protocols.
const (
	XrayVLESS       XrayProtocol = "vless"
	XrayVMess       XrayProtocol = "vmess"
	XrayTrojan      XrayProtocol = "trojan"
	XrayShadowsocks XrayProtocol = "shadowsocks"
)

// XrayClientSpec describes a single client entry inside an addressable Xray inbound.
type XrayClientSpec struct {
	InboundTag string       `json:"inbound_tag,omitempty"`
	Protocol   XrayProtocol `json:"protocol"`
	ID         string       `json:"id,omitempty"`       // VLESS / VMess UUID
	Flow       string       `json:"flow,omitempty"`     // e.g. xtls-rprx-vision
	Password   string       `json:"password,omitempty"` // Trojan / Shadowsocks
	Method     string       `json:"method,omitempty"`   // Shadowsocks cipher
	Email      string       `json:"email,omitempty"`    // StatsService identifier
}

// Validate checks protocol-specific required fields for an Xray client entry.
func (c *XrayClientSpec) Validate() error {
	switch c.Protocol {
	case XrayVLESS, XrayVMess:
		if strings.TrimSpace(c.ID) == "" {
			return fmt.Errorf("%w: %s client requires id", domain.ErrInvalidInput, c.Protocol)
		}
	case XrayTrojan:
		if strings.TrimSpace(c.Password) == "" {
			return fmt.Errorf("%w: trojan client requires password", domain.ErrInvalidInput)
		}
	case XrayShadowsocks:
		if strings.TrimSpace(c.Password) == "" || strings.TrimSpace(c.Method) == "" {
			return fmt.Errorf("%w: shadowsocks client requires method and password", domain.ErrInvalidInput)
		}
	default:
		return fmt.Errorf("%w: unsupported xray protocol %q", domain.ErrInvalidInput, c.Protocol)
	}
	return nil
}

// XrayClientParams holds public Xray VLESS Reality server parameters needed to render client links.
type XrayClientParams struct {
	Container    string `json:"container,omitempty"`
	ConfigPath   string `json:"config_path,omitempty"`
	InboundTag   string `json:"inbound_tag,omitempty"`
	Protocol     string `json:"protocol,omitempty"`
	EndpointHost string `json:"endpoint_host,omitempty"`
	ListenPort   int    `json:"listen_port,omitempty"`
	PublicKey    string `json:"public_key,omitempty"`
	SNI          string `json:"sni,omitempty"`
	ShortID      string `json:"short_id,omitempty"`
	Flow         string `json:"flow,omitempty"`
	Fingerprint  string `json:"fingerprint,omitempty"`
}

// GenerateUUIDv4 generates a cryptographically random RFC 4122 v4 UUID for Xray VLESS clients.
func GenerateUUIDv4() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate uuid: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// BuildVLESSRealityURI renders a standard VLESS Reality share URI compatible with
// DefaultVPN, AmneziaVPN, Happ, v2rayNG, and Nekoray.
func BuildVLESSRealityURI(p *XrayClientParams, uuid, name string) (string, error) {
	if p == nil || strings.TrimSpace(p.EndpointHost) == "" || p.ListenPort < 1 || p.ListenPort > 65535 {
		return "", fmt.Errorf("%w: incomplete Xray server endpoint/port", domain.ErrInvalidInput)
	}
	if strings.TrimSpace(uuid) == "" {
		return "", fmt.Errorf("%w: xray client uuid is required", domain.ErrInvalidInput)
	}
	q := url.Values{}
	q.Set("encryption", "none")
	q.Set("type", "tcp")
	flow := strings.TrimSpace(p.Flow)
	if flow == "" {
		flow = "xtls-rprx-vision"
	}
	q.Set("flow", flow)
	if strings.TrimSpace(p.PublicKey) != "" {
		q.Set("security", "reality")
		q.Set("pbk", strings.TrimSpace(p.PublicKey))
		fp := strings.TrimSpace(p.Fingerprint)
		if fp == "" {
			fp = "chrome"
		}
		q.Set("fp", fp)
		if sni := strings.TrimSpace(p.SNI); sni != "" {
			q.Set("sni", sni)
		}
		if sid := strings.TrimSpace(p.ShortID); sid != "" {
			q.Set("sid", sid)
		}
	}
	hostPort := net.JoinHostPort(strings.TrimSpace(p.EndpointHost), strconv.Itoa(p.ListenPort))
	u := &url.URL{
		Scheme:   "vless",
		User:     url.User(strings.TrimSpace(uuid)),
		Host:     hostPort,
		RawQuery: q.Encode(),
		Fragment: strings.TrimSpace(name),
	}
	return u.String(), nil
}
