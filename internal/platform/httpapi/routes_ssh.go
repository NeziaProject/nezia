// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
)

func (s *Server) handleNodeSSHProbe(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.allowPerMinute("ssh-probe:"+clientIP(r), 12) {
		writeError(w, http.StatusTooManyRequests, "too many SSH probe requests")
		return
	}
	var req struct {
		Host          string `json:"host"`
		Port          int    `json:"port"`
		User          string `json:"user"`
		Password      string `json:"password"`
		PrivateKeyPEM string `json:"private_key_pem"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid SSH probe request")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	res, err := probeRemoteSSH(ctx, &sshAuthParams{
		Host:          req.Host,
		Port:          req.Port,
		User:          req.User,
		Password:      req.Password,
		PrivateKeyPEM: req.PrivateKeyPEM,
		AllowPrivate:  s.cfg.AllowPrivateSSH,
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleNodeSSHBootstrap(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.allowPerMinute("ssh-boot:"+clientIP(r), 6) {
		writeError(w, http.StatusTooManyRequests, "too many SSH bootstrap requests")
		return
	}
	var req struct {
		Name                  string `json:"name"`
		Role                  string `json:"role"`
		Engine                string `json:"engine"`
		SafeMerge             bool   `json:"safe_merge"`
		Endpoint              string `json:"endpoint"`
		Host                  string `json:"host"`
		Port                  int    `json:"port"`
		User                  string `json:"user"`
		Password              string `json:"password"`
		PrivateKeyPEM         string `json:"private_key_pem"`
		ExpectedHostKeySHA256 string `json:"expected_host_key_sha256"`
		ControlPlaneURL       string `json:"control_plane_url"`
		AutoHarden            bool   `json:"auto_harden"`
		AutoSetupAWG          bool   `json:"auto_setup_awg"`
		AWGPort               int    `json:"awg_port"`
		TargetExitNodeID      string `json:"target_exit_node_id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid SSH bootstrap request")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "node name is required")
		return
	}
	if strings.TrimSpace(req.ExpectedHostKeySHA256) == "" {
		writeError(w, http.StatusBadRequest, "SSH host key fingerprint is required (run probe first)")
		return
	}
	cpURL := strings.TrimSpace(req.ControlPlaneURL)
	if !strings.HasPrefix(cpURL, "http://") && !strings.HasPrefix(cpURL, "https://") {
		writeError(w, http.StatusBadRequest, "valid control_plane_url (http:// or https://) is required")
		return
	}
	if strings.ContainsAny(cpURL, "\r\n ") {
		writeError(w, http.StatusBadRequest, "control_plane_url must not contain whitespace")
		return
	}

	role := normalizeRole(req.Role)
	engine, safeMerge, errMsg := validateRoleEngine(role, req.Engine, req.SafeMerge)
	if errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}

	rawTok, err := auth.RandomToken(32)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	ep := strings.TrimSpace(req.Endpoint)
	if ep == "" {
		ep = strings.TrimSpace(req.Host)
	}
	node := &domain.Node{
		Name:           name,
		Role:           role,
		Engine:         engine,
		SafeMerge:      safeMerge,
		Endpoint:       ep,
		AgentTokenHash: auth.HashToken(rawTok),
	}
	if err := s.store.CreateNode(r.Context(), node); err != nil {
		writeDomainError(w, err)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 180*time.Second)
	defer cancel()
	if err := bootstrapRemoteSSH(ctx, &sshBootstrapParams{
		Auth: &sshAuthParams{
			Host:          req.Host,
			Port:          req.Port,
			User:          req.User,
			Password:      req.Password,
			PrivateKeyPEM: req.PrivateKeyPEM,
			AllowPrivate:  s.cfg.AllowPrivateSSH,
		},
		NodeName:     node.Name,
		Engine:       node.Engine,
		ExpectedFP:   req.ExpectedHostKeySHA256,
		EndpointURL:  cpURL,
		AgentToken:   rawTok,
		InstallURL:   s.cfg.SSHInstallURL,
		PKI:          s.pki,
		PublicDomain: s.cfg.PublicDomain,
	}); err != nil {
		_ = s.store.DeleteNode(r.Context(), node.ID)
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	turnkey := s.applyBootstrapTurnkey(r.Context(), node, req.AutoHarden, req.AutoSetupAWG, req.AWGPort, req.TargetExitNodeID)

	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID:  actorFrom(r.Context()).AdminID,
		Contour:  actorFrom(r.Context()).Contour,
		Action:   "ssh_bootstrap_node",
		TargetID: node.ID,
	})
	writeJSON(w, http.StatusCreated, map[string]any{"node": node, "turnkey": turnkey})
}

func normalizeRole(raw string) domain.NodeRole {
	switch domain.NodeRole(strings.TrimSpace(raw)) {
	case domain.NodeRoleEntry:
		return domain.NodeRoleEntry
	case domain.NodeRoleExit:
		return domain.NodeRoleExit
	case domain.NodeRoleRelay:
		return domain.NodeRoleRelay
	default:
		return domain.NodeRoleStandalone
	}
}

func validateRoleEngine(role domain.NodeRole, rawEngine string, safeMerge bool) (engine domain.DataplaneEngine, merged bool, errMsg string) {
	if role == domain.NodeRoleRelay {
		return domain.EngineKernel, false, ""
	}
	eng := domain.DataplaneEngine(strings.TrimSpace(rawEngine))
	if eng == "" {
		eng = domain.EngineAuto
	}
	if (role == domain.NodeRoleEntry || role == domain.NodeRoleExit) && eng == domain.EngineDocker {
		return "", false, "Docker Lite engine is only supported for standalone nodes"
	}
	return eng, safeMerge, ""
}

func parseProbeOutput(raw string) *SSHProbeResult {
	res := &SSHProbeResult{
		AmneziaContainers: []string{},
		HostAWGInterfaces: []string{},
	}
	for _, line := range strings.Split(raw, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch k {
		case "OS":
			res.OS = v
		case "KERNEL":
			res.Kernel = v
		case "ARCH":
			res.Arch = v
		case "RAM_MB":
			res.RAMMB, _ = strconv.Atoi(v)
		case "AWG_KMOD":
			res.HasAWGKmod = v == "1"
		case "DOCKER":
			res.HasDocker = v == "1"
		case "AMNEZIA":
			res.AmneziaContainers = splitNonEmptyCSV(v)
		case "HOST_AWG":
			res.HostAWGInterfaces = splitNonEmptyCSV(v)
		case "AGENT":
			res.HasAgent = v == "1"
		}
	}
	switch {
	case len(res.AmneziaContainers) > 0:
		res.RecommendedEngine = "docker"
		res.RecommendedSafeMerge = true
	case res.HasAWGKmod || len(res.HostAWGInterfaces) > 0:
		res.RecommendedEngine = "kernel"
		res.RecommendedSafeMerge = len(res.HostAWGInterfaces) > 0
	default:
		res.RecommendedEngine = "auto"
		res.RecommendedSafeMerge = false
	}
	return res
}

func splitNonEmptyCSV(s string) []string {
	if s == "" {
		return []string{}
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}
