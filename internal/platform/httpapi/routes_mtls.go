// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
)

const defaultFleetMTLSAddr = ":8443"

func (s *Server) handleGetMTLSSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cfgAddr := s.cfg.MTLSAddr
	if !s.cfg.MTLSAddrFromEnv {
		if st, err := s.store.GetSetting(ctx, fleet.SettingFleetMTLSAddr); err == nil && st != nil {
			cfgAddr = strings.TrimSpace(st.Value)
		}
	}

	port := 0
	if _, pStr, err := net.SplitHostPort(s.cfg.MTLSAddr); err == nil {
		port, _ = strconv.Atoi(pStr)
	}
	serverIP := s.detectServerPublicIP(ctx)
	recommendedURL := ""
	if port > 0 && serverIP != "" {
		recommendedURL = "https://" + net.JoinHostPort(serverIP, strconv.Itoa(port))
	}

	var allowedIPs []string
	firewallActive := false
	if fw := s.fleet.CurrentMTLSFirewall(ctx); fw != nil && fw.Enabled {
		firewallActive = true
		allowedIPs = fw.AllowedIPs
	}

	sans, expiresAt := inspectFleetMTLSCert(s.cfg.PKIDir)
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":         s.cfg.MTLSAddr != "",
		"active_addr":     s.cfg.MTLSAddr,
		"configured_addr": cfgAddr,
		"managed_by_env":  s.cfg.MTLSAddrFromEnv,
		"port":            port,
		"server_ip":       serverIP,
		"recommended_url": recommendedURL,
		"firewall_active": firewallActive,
		"allowed_ips":     allowedIPs,
		"cert_sans":       sans,
		"cert_expires_at": expiresAt,
	})
}

func (s *Server) handlePutMTLSSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool   `json:"enabled"`
		Addr    string `json:"addr"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	nextAddr := ""
	if req.Enabled {
		nextAddr = strings.TrimSpace(req.Addr)
		if nextAddr == "" {
			nextAddr = defaultFleetMTLSAddr
		}
		if err := validateMTLSBindAddr(nextAddr); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		_, resolvedMTLS, shifted := resolveListenerOverlap(s.cfg.LoopbackAddr, nextAddr, detectLocalHostPublicIPs())
		if shifted && resolvedMTLS != nextAddr {
			nextAddr = resolvedMTLS
		} else if shifted {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("Fleet mTLS %s collides with loopback %s — bind mTLS to <public_ip>:8443 or move NEZIA_LOOPBACK_ADDR to 127.0.0.1:8000", nextAddr, s.cfg.LoopbackAddr))
			return
		}
	}
	if s.cfg.MTLSAddrFromEnv && nextAddr != s.cfg.MTLSAddr {
		writeError(w, http.StatusConflict, "Fleet mTLS address is pinned by NEZIA_MTLS_ADDR in /etc/nezia/serve.env; remove it there to manage mTLS from WebUI")
		return
	}

	ctx := r.Context()
	if err := s.store.UpsertSetting(ctx, &domain.SystemSetting{
		Key:   fleet.SettingFleetMTLSAddr,
		Value: nextAddr,
	}); err != nil {
		writeDomainError(w, err)
		return
	}
	s.fleet.SetMTLSAddr(nextAddr)
	if cpID := s.cpOTANodeID(ctx); cpID != "" {
		_, _ = s.store.BumpNodeGeneration(ctx, cpID)
	}
	_ = s.store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID:  actorFrom(ctx).AdminID,
		Contour:  actorFrom(ctx).Contour,
		Action:   "update_mtls_settings",
		TargetID: nextAddr,
	})

	changed := nextAddr != s.cfg.MTLSAddr
	restartScheduled := changed && s.onRestart != nil
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                true,
		"enabled":           nextAddr != "",
		"addr":              nextAddr,
		"restart_scheduled": restartScheduled,
	})
	if restartScheduled {
		go func() {
			time.Sleep(350 * time.Millisecond)
			s.onRestart()
		}()
	}
}

func validateMTLSBindAddr(addr string) error {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid mTLS bind address %q (expected host:port or :8443)", addr)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1024 || port > 65535 {
		return fmt.Errorf("invalid mTLS port %q (must be 1024–65535)", portStr)
	}
	if host != "" && host != "0.0.0.0" && host != "::" {
		if net.ParseIP(host) == nil {
			return fmt.Errorf("mTLS bind host %q must be an IP address or empty", host)
		}
	}
	return nil
}

func inspectFleetMTLSCert(pkiDir string) (sans []string, expiresAt *time.Time) {
	if strings.TrimSpace(pkiDir) == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(filepath.Join(pkiDir, "nezia-fleet-mtls.crt")) //nolint:gosec // fixed PKI filename inside configured PKIDir
	if err != nil {
		return nil, nil
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return nil, nil
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, nil
	}
	sans = append(sans, cert.DNSNames...)
	for _, ip := range cert.IPAddresses {
		sans = append(sans, ip.String())
	}
	exp := cert.NotAfter.UTC()
	return sans, &exp
}
