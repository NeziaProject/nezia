// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

func (s *Server) handleGetDomainSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cfgDomain := s.cfg.PublicDomain
	if !s.cfg.PublicDomainFromEnv {
		if st, err := s.store.GetSetting(ctx, "public_domain"); err == nil && st != nil {
			cfgDomain = strings.TrimSpace(st.Value)
		}
	}
	subOnly := s.cfg.PublicSubOnly
	if st, err := s.store.GetSetting(ctx, "public_sub_only"); err == nil && st != nil {
		subOnly = strings.EqualFold(strings.TrimSpace(st.Value), "true")
	}
	pubURL := ""
	if st, err := s.store.GetSetting(ctx, "public_base_url"); err == nil && st != nil {
		pubURL = strings.TrimSpace(st.Value)
	}

	certStatus := "disabled"
	var certExpires *time.Time
	certIssuer := ""
	if s.cfg.PublicDomain != "" {
		certStatus = "pending"
		if exp, issuer, ok := inspectCachedAutocert(s.cfg.CertCacheDir, s.cfg.PublicDomain); ok {
			certStatus = "active"
			certExpires = &exp
			certIssuer = issuer
		}
	}

	serverIP := s.detectServerPublicIP(ctx)
	vpnURL, vpnIP := formatVPNAccessURL(s.cfg.VPNGatewayAddr)
	vpnIfaces, sshPort := s.detectCPAccessMeta(ctx)
	sshTunnelCmd := buildSSHTunnelCommand(serverIP, sshPort, s.cfg.LoopbackAddr)

	writeJSON(w, http.StatusOK, map[string]any{
		"active_domain":     s.cfg.PublicDomain,
		"configured_domain": cfgDomain,
		"managed_by_env":    s.cfg.PublicDomainFromEnv,
		"public_sub_only":   subOnly,
		"public_url":        pubURL,
		"server_ip":         serverIP,
		"can_bind_443":      hasCapNetBindService(),
		"cert_status":       certStatus,
		"cert_expires_at":   certExpires,
		"cert_issuer":       certIssuer,
		"vpn_url":           vpnURL,
		"vpn_ip":            vpnIP,
		"vpn_interfaces":    vpnIfaces,
		"loopback_addr":     s.cfg.LoopbackAddr,
		"ssh_port":          sshPort,
		"ssh_tunnel_cmd":    sshTunnelCmd,
		"mtls_addr":         s.cfg.MTLSAddr,
	})
}

func (s *Server) handleCheckDomain(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Domain string `json:"domain"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	dom := normalizeDomainInput(req.Domain)
	if !isValidPublicDomain(dom) {
		writeJSON(w, http.StatusOK, map[string]any{
			"valid":        false,
			"domain":       dom,
			"dns_matches":  false,
			"can_bind_443": hasCapNetBindService(),
			"warnings":     []string{"Enter a valid public domain name (e.g. myvpn.dedyn.io or vpn.example.com), not an IP address."},
		})
		return
	}

	expectedIP := s.detectServerPublicIP(r.Context())
	warnings := domainProviderWarnings(dom)
	providerHint := domainProviderHint(dom)

	lookupCtx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupIPAddr(lookupCtx, dom)
	resolved := make([]string, 0, len(addrs))
	dnsMatches := false
	for _, a := range addrs {
		ipStr := a.IP.String()
		resolved = append(resolved, ipStr)
		if expectedIP != "" && ipStr == expectedIP {
			dnsMatches = true
		}
	}
	if err != nil || len(resolved) == 0 {
		warnings = append(warnings, "DNS lookup returned no A/AAAA records yet. Create an A record pointing to this server and retry in 1–2 minutes.")
	} else if expectedIP != "" && !dnsMatches {
		warnings = append(warnings, "Domain resolves to "+strings.Join(resolved, ", ")+", not this server ("+expectedIP+").")
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"valid":         true,
		"domain":        dom,
		"resolved_ips":  resolved,
		"expected_ip":   expectedIP,
		"dns_matches":   dnsMatches,
		"can_bind_443":  hasCapNetBindService(),
		"provider_hint": providerHint,
		"warnings":      warnings,
	})
}

func (s *Server) handleApplyDomain(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Domain          string `json:"domain"`
		PublicSubOnly   bool   `json:"public_sub_only"`
		UpdatePublicURL *bool  `json:"update_public_url"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	dom := normalizeDomainInput(req.Domain)
	if dom != "" && !isValidPublicDomain(dom) {
		writeError(w, http.StatusBadRequest, "invalid public domain name")
		return
	}
	if s.cfg.PublicDomainFromEnv && dom != s.cfg.PublicDomain {
		writeError(w, http.StatusConflict, "domain is pinned by NEZIA_DOMAIN in /etc/nezia/serve.env; remove it there to manage HTTPS from WebUI")
		return
	}

	ctx := r.Context()
	if err := s.store.UpsertSetting(ctx, &domain.SystemSetting{Key: "public_domain", Value: dom}); err != nil {
		writeDomainError(w, err)
		return
	}
	if err := s.store.UpsertSetting(ctx, &domain.SystemSetting{Key: "public_sub_only", Value: strconv.FormatBool(req.PublicSubOnly)}); err != nil {
		writeDomainError(w, err)
		return
	}
	updateURL := req.UpdatePublicURL == nil || *req.UpdatePublicURL
	if updateURL {
		if dom != "" {
			_ = s.store.UpsertSetting(ctx, &domain.SystemSetting{Key: "public_base_url", Value: "https://" + dom})
		} else if s.cfg.PublicDomain != "" {
			if cur, gErr := s.store.GetSetting(ctx, "public_base_url"); gErr == nil && cur != nil &&
				strings.EqualFold(strings.TrimRight(strings.TrimSpace(cur.Value), "/"), "https://"+s.cfg.PublicDomain) {
				_ = s.store.UpsertSetting(ctx, &domain.SystemSetting{Key: "public_base_url", Value: ""})
			}
		}
	}
	_ = s.store.InsertAuditLog(ctx, &domain.AuditLog{
		ActorID:  actorFrom(ctx).AdminID,
		Action:   "update_domain",
		TargetID: dom,
	})

	changed := dom != s.cfg.PublicDomain || req.PublicSubOnly != s.cfg.PublicSubOnly
	restartScheduled := changed && s.onRestart != nil
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                true,
		"domain":            dom,
		"public_sub_only":   req.PublicSubOnly,
		"restart_scheduled": restartScheduled,
	})
	if restartScheduled {
		go func() {
			time.Sleep(350 * time.Millisecond)
			s.onRestart()
		}()
	}
}
