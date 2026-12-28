// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/vpn"
)

func (s *Server) handleHardenNodeSSH(w http.ResponseWriter, r *http.Request) {
	node, err := s.store.GetNodeByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	var req struct {
		DisablePasswordAuth bool   `json:"disable_password_auth"`
		SSHPort             int    `json:"ssh_port"`
		AuthorizedKey       string `json:"authorized_key"`
	}
	if err = decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid SSH hardening payload")
		return
	}
	key := strings.TrimSpace(req.AuthorizedKey)
	if !req.DisablePasswordAuth && req.SSHPort == 0 && key == "" {
		writeError(w, http.StatusBadRequest, "specify disable_password_auth, ssh_port, or authorized_key")
		return
	}
	if req.SSHPort != 0 && (req.SSHPort < 22 || req.SSHPort > 65535) {
		writeError(w, http.StatusBadRequest, "ssh_port must be between 22 and 65535")
		return
	}
	if key != "" && !validOpenSSHPubKey(key) {
		writeError(w, http.StatusBadRequest, "invalid SSH public key format (expected ssh-ed25519, ssh-rsa, or ecdsa-sha2-*)")
		return
	}

	spec := &fleet.SSHHardenSpec{
		RequestID:           uuid.NewString(),
		DisablePasswordAuth: req.DisablePasswordAuth,
		SSHPort:             req.SSHPort,
		AuthorizedKey:       key,
		TargetGen:           node.DesiredGeneration + 1,
	}
	rawSpec, err := json.Marshal(spec)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	if err = s.store.UpsertSetting(r.Context(), &domain.SystemSetting{
		Key:   fleet.SSHHardenSettingKey(node.ID),
		Value: string(rawSpec),
	}); err != nil {
		writeDomainError(w, err)
		return
	}
	gen, err := s.store.BumpNodeGeneration(r.Context(), node.ID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	if gen != spec.TargetGen {
		spec.TargetGen = gen
		if updated, mErr := json.Marshal(spec); mErr == nil {
			_ = s.store.UpsertSetting(r.Context(), &domain.SystemSetting{Key: fleet.SSHHardenSettingKey(node.ID), Value: string(updated)})
		}
	}
	_ = s.store.InsertFleetEvent(r.Context(), &domain.FleetEvent{
		NodeID: node.ID, Severity: severityInfo, Kind: "ssh_harden_queued",
		Message: fmt.Sprintf("Node %s SSH hardening queued (rev %d)", node.Name, gen),
	})
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID: actorFrom(r.Context()).AdminID, Contour: actorFrom(r.Context()).Contour,
		Action: "harden_node_ssh", TargetID: node.ID,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"request_id":         spec.RequestID,
		keyDesiredGeneration: gen,
	})
}

func validOpenSSHPubKey(line string) bool {
	if strings.ContainsAny(line, "\r\n") {
		return false
	}
	fields := strings.Fields(line)
	if len(fields) < 2 || len(fields[1]) < 32 {
		return false
	}
	switch fields[0] {
	case "ssh-ed25519", "ssh-rsa",
		"ecdsa-sha2-nistp256", "ecdsa-sha2-nistp384", "ecdsa-sha2-nistp521",
		"sk-ssh-ed25519@openssh.com", "sk-ecdsa-sha2-nistp256@openssh.com":
		return true
	default:
		return false
	}
}

type turnkeyBootstrapOpts struct {
	AutoHarden             bool
	AutoSetupAWG           bool
	AWGEngine              string
	UpgradeKernelAndReboot bool
	AWGPort                int
	AWGI1                  string
	TargetExitNodeID       string
}

func (s *Server) applyBootstrapTurnkey(ctx context.Context, node *domain.Node, opts *turnkeyBootstrapOpts) map[string]any {
	out := map[string]any{}
	if opts == nil {
		return out
	}
	if opts.AutoHarden {
		if node.Engine == domain.EngineDocker {
			node.HardeningProfile = "docker-safe"
		} else {
			node.HardeningProfile = "enforce-d47"
		}
		_ = s.store.UpdateNode(ctx, node)
		if gen, err := s.store.BumpNodeGeneration(ctx, node.ID); err == nil {
			node.DesiredGeneration = gen
			out["hardening_profile"] = node.HardeningProfile
		}
	}

	if opts.AutoSetupAWG && node.Role != domain.NodeRoleRelay && node.Engine != domain.EngineDocker {
		port := opts.AWGPort
		if port != 443 && (port < 1024 || port > 65535) {
			port = vpn.RandomAWGPort(nil)
		}
		eng := strings.TrimSpace(opts.AWGEngine)
		if eng == "" {
			if node.Engine == domain.EngineUserspace {
				eng = "userspace"
			} else {
				eng = "kernel"
			}
		}
		if plan, err := vpn.BuildAWG31Plan(&vpn.AWG31PlanOptions{
			Mode:                   "parallel",
			Engine:                 eng,
			InterfaceName:          "awg0",
			ListenPort:             port,
			SubnetPrefix:           "10.8.1",
			I1:                     opts.AWGI1,
			UpgradeKernelAndReboot: opts.UpgradeKernelAndReboot,
		}); err == nil {
			if gen, gErr := s.store.BumpNodeGeneration(ctx, node.ID); gErr == nil {
				node.DesiredGeneration = gen
				spec := &fleet.AWGSetupSpec{
					RequestID:              uuid.NewString(),
					Mode:                   plan.Mode,
					Engine:                 plan.Engine,
					UpgradeKernelAndReboot: plan.UpgradeKernelAndReboot,
					InterfaceName:          plan.InterfaceName,
					ListenPort:             plan.ListenPort,
					SubnetPrefix:           plan.SubnetPrefix,
					I1:                     plan.I1,
					TargetGen:              gen,
				}
				if raw, mErr := json.Marshal(spec); mErr == nil {
					_ = s.store.UpsertSetting(ctx, &domain.SystemSetting{
						Key:   fleet.AWGSetupSettingKey(node.ID),
						Value: string(raw),
					})
					_ = s.store.UpsertSetting(ctx, &domain.SystemSetting{
						Key:   fleet.AWGSetupErrSettingKey(node.ID),
						Value: "",
					})
					_ = s.store.InsertFleetEvent(ctx, &domain.FleetEvent{
						NodeID: node.ID, Severity: severityInfo, Kind: "awg_setup_queued",
						Message: fmt.Sprintf("Node %s turnkey AWG 3.1+ (%s) setup queued (%s :%d/udp, rev %d)", node.Name, plan.Engine, plan.InterfaceName, plan.ListenPort, gen),
					})
					out["awg_setup_engine"] = plan.Engine
					out["awg_setup_port"] = plan.ListenPort
					out["awg_setup_gen"] = gen
				}
			}
		}
	}

	if node.Role == domain.NodeRoleRelay && strings.TrimSpace(opts.TargetExitNodeID) != "" {
		if target, err := s.store.GetNodeByID(ctx, strings.TrimSpace(opts.TargetExitNodeID)); err == nil {
			tPort := parseEndpointPort(target.Endpoint, 44820)
			lHost := node.Endpoint
			if h, _, splitErr := net.SplitHostPort(lHost); splitErr == nil {
				lHost = h
			}
			relayID := node.ID
			fwd := &domain.RelayForward{
				RelayNodeID:  &relayID,
				TargetNodeID: target.ID,
				Protocol:     domain.RelayProtoUDP,
				ListenHost:   lHost,
				ListenPort:   tPort,
				TargetPort:   tPort,
				Region:       node.Name,
				Label:        node.Name + " -> " + target.Name,
				Enabled:      true,
			}
			if cErr := s.store.CreateRelay(ctx, fwd); cErr == nil {
				if gen, gErr := s.store.BumpNodeGeneration(ctx, node.ID); gErr == nil {
					node.DesiredGeneration = gen
				}
				out["relay_id"] = fwd.ID
			}
		}
	}
	return out
}

func parseEndpointPort(ep string, fallback int) int {
	if _, p, err := net.SplitHostPort(strings.TrimSpace(ep)); err == nil {
		if n, convErr := strconv.Atoi(p); convErr == nil && n > 0 && n <= 65535 {
			return n
		}
	}
	return fallback
}
