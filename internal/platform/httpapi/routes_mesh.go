// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/netip"
	"regexp"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/core/store"
)

var reMeshIfaceName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,15}$`)

func (s *Server) handlePatchNodeInterface(w http.ResponseWriter, r *http.Request) {
	node, err := s.store.GetNodeByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	ifaceName := strings.TrimSpace(r.PathValue("name"))
	ifaces, err := s.store.ListNodeInterfaces(r.Context(), node.ID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	var target *domain.NodeInterface
	for i := range ifaces {
		if ifaces[i].Name == ifaceName {
			target = &ifaces[i]
			break
		}
	}
	if target == nil {
		writeError(w, http.StatusNotFound, "interface not found on node")
		return
	}
	var req struct {
		ManageMode     string    `json:"manage_mode"`
		NetworkRole    string    `json:"network_role"`
		AllowedSources *[]string `json:"allowed_sources"`
	}
	if err = decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid interface update payload")
		return
	}
	updatedParams, err := fleet.UpdateInterfaceMeta(
		target.ClientParams,
		strings.ToLower(strings.TrimSpace(req.ManageMode)),
		strings.ToLower(strings.TrimSpace(req.NetworkRole)),
	)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	target.ClientParams = updatedParams
	if req.AllowedSources != nil {
		norm, nErr := fleet.NormalizeAllowedSources(*req.AllowedSources)
		if nErr != nil {
			writeError(w, http.StatusBadRequest, nErr.Error())
			return
		}
		target.AllowedSources = norm
	} else {
		target.AllowedSources = nil
	}
	if err = s.store.UpsertNodeInterface(r.Context(), target); err != nil {
		writeDomainError(w, err)
		return
	}
	gen, err := s.store.BumpNodeGeneration(r.Context(), node.ID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID: actorFrom(r.Context()).AdminID, Contour: actorFrom(r.Context()).Contour,
		Action: "patch_node_interface", TargetID: node.ID + ":" + target.Name,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"interface":          target,
		keyDesiredGeneration: gen,
	})
}

func (s *Server) handleGetNodeMesh(w http.ResponseWriter, r *http.Request) {
	node, err := s.store.GetNodeByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	pol := s.fleet.GetMeshPolicy(r.Context(), node.ID)
	if pol == nil {
		pol = &fleet.MeshPolicy{}
	}
	type routedHint struct {
		InterfaceName string `json:"interface_name"`
		PeerName      string `json:"peer_name"`
		CIDR          string `json:"cidr"`
	}
	hints := make([]routedHint, 0)
	if peers, _, pErr := s.store.ListPeers(r.Context(), &store.PeerFilter{NodeID: node.ID, Limit: 200}); pErr == nil {
		for i := range peers {
			p := &peers[i]
			for _, raw := range []string{p.RoutedCIDRs, p.AllowedIPs} {
				for part := range strings.SplitSeq(raw, ",") {
					c := strings.TrimSpace(part)
					if c == "" || strings.HasSuffix(c, "/32") || strings.HasSuffix(c, "/128") {
						continue
					}
					if pfx, err := netip.ParsePrefix(c); err == nil {
						hints = append(hints, routedHint{
							InterfaceName: p.InterfaceName,
							PeerName:      p.Name,
							CIDR:          pfx.Masked().String(),
						})
					}
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		keyPolicy:      pol,
		"routed_hints": hints,
	})
}

func (s *Server) handlePutNodeMesh(w http.ResponseWriter, r *http.Request) {
	node, err := s.store.GetNodeByID(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	var pol fleet.MeshPolicy
	if err = decodeJSON(r, &pol); err != nil {
		writeError(w, http.StatusBadRequest, "invalid mesh policy payload")
		return
	}
	cleanPol, err := validateMeshPolicy(&pol)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	raw, err := json.Marshal(cleanPol)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	if err = s.store.UpsertSetting(r.Context(), &domain.SystemSetting{
		Key:   fleet.MeshPolicySettingKey(node.ID),
		Value: string(raw),
	}); err != nil {
		writeDomainError(w, err)
		return
	}
	gen, err := s.store.BumpNodeGeneration(r.Context(), node.ID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	_ = s.store.InsertFleetEvent(r.Context(), &domain.FleetEvent{
		NodeID: node.ID, Severity: severityInfo, Kind: "mesh_updated",
		Message: fmt.Sprintf("Node %s mesh policy updated (%d P2P, %d bridges, rev %d)", node.Name, len(cleanPol.P2PIfaces), len(cleanPol.Bridges), gen),
	})
	_ = s.store.InsertAuditLog(r.Context(), &domain.AuditLog{
		ActorID: actorFrom(r.Context()).AdminID, Contour: actorFrom(r.Context()).Contour,
		Action: "update_node_mesh", TargetID: node.ID,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		keyPolicy:            cleanPol,
		keyDesiredGeneration: gen,
	})
}

func validateMeshPolicy(in *fleet.MeshPolicy) (*fleet.MeshPolicy, error) {
	out := &fleet.MeshPolicy{MSSClamping: in.MSSClamping}
	seenP2P := make(map[string]bool)
	for _, raw := range in.P2PIfaces {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if !reMeshIfaceName.MatchString(name) {
			return nil, fmt.Errorf("invalid interface name %q", raw)
		}
		if !seenP2P[name] {
			seenP2P[name] = true
			out.P2PIfaces = append(out.P2PIfaces, name)
		}
	}
	for _, br := range in.Bridges {
		from := strings.TrimSpace(br.FromIface)
		to := strings.TrimSpace(br.ToIface)
		if !reMeshIfaceName.MatchString(from) || !reMeshIfaceName.MatchString(to) {
			return nil, fmt.Errorf("invalid bridge interfaces %q -> %q", br.FromIface, br.ToIface)
		}
		if from == to {
			return nil, fmt.Errorf("bridge source and destination must differ (%s); use P2P instead", from)
		}
		var cidrs []string
		for _, c := range br.DestCIDRs {
			s := strings.TrimSpace(c)
			if s == "" {
				continue
			}
			pfx, err := netip.ParsePrefix(s)
			if err != nil {
				return nil, fmt.Errorf("invalid CIDR %q", s)
			}
			cidrs = append(cidrs, pfx.Masked().String())
		}
		out.Bridges = append(out.Bridges, fleet.MeshRule{
			FromIface: from,
			ToIface:   to,
			DestCIDRs: cidrs,
		})
	}
	return out, nil
}
