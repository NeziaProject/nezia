// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
	"github.com/NeziaProject/nezia/internal/dataplane/audit"
	"github.com/NeziaProject/nezia/internal/dataplane/awg"
	"github.com/NeziaProject/nezia/internal/dataplane/driver"
	"github.com/NeziaProject/nezia/internal/dataplane/relay"
	"github.com/NeziaProject/nezia/internal/dataplane/xray"
)

// HostApplier drives real kernel/userspace/Docker targets, nftables relays, and D-47 baseline.
type HostApplier struct {
	Log *slog.Logger
}

// Apply reconciles D-47 baseline, AWG/Xray instances, and L4 nftables relays.
func (a *HostApplier) Apply(ctx context.Context, st *agentv1.DesiredState) (*ApplyOutcome, error) {
	out := &ApplyOutcome{Containers: make([]agentv1.ContainerStatus, 0, len(st.Containers))}
	details := make([]string, 0, len(st.Containers)+2)

	hasDocker := false
	for i := range st.Containers {
		cs := &st.Containers[i]
		if cs.Engine == "docker" || (cs.Name != "" && cs.Name != "host" && strings.HasPrefix(cs.Name, "amnezia-")) {
			hasDocker = true
		}
	}
	if st.HardeningProfile == "enforce-d47" || st.HardeningProfile == "D-47+D-50" || st.HardeningProfile == "docker-safe" {
		dockerSafe := hasDocker || st.HardeningProfile == "docker-safe"
		d47Opts := collectD47Options(st, dockerSafe)
		if fixed := audit.ApplyBaselineD47WithOptions(ctx, d47Opts, a.Log); len(fixed) > 0 {
			details = append(details, "d47:"+strings.Join(fixed, ","))
		}
	}

	for i := range st.Containers {
		cs := &st.Containers[i]
		safeMerge := st.SafeMerge || cs.SafeMerge
		switch cs.Protocol {
		case "awg":
			status, detail, ext, err := a.applyAWG(ctx, cs, safeMerge)
			if err != nil {
				return nil, err
			}
			out.Containers = append(out.Containers, status)
			out.ExternalPeers = append(out.ExternalPeers, ext...)
			details = append(details, detail)
		case "xray":
			status, detail, ext, err := a.applyXray(ctx, cs, safeMerge)
			if err != nil {
				return nil, err
			}
			out.Containers = append(out.Containers, status)
			out.ExternalPeers = append(out.ExternalPeers, ext...)
			details = append(details, detail)
		default:
			return nil, fmt.Errorf("instance %s: unsupported protocol %q", cs.Name, cs.Protocol)
		}
	}

	if st.Relays != nil {
		count, err := relay.Sync(ctx, st.Relays, st.State == agentv1.StateDraining, a.Log)
		if err != nil {
			return nil, fmt.Errorf("reconcile relays: %w", err)
		}
		details = append(details, fmt.Sprintf("relays:%d", count))
	}

	if st.MeshPolicy != nil {
		rules, err := relay.SyncMesh(ctx, st.MeshPolicy, a.Log)
		if err != nil {
			return nil, fmt.Errorf("reconcile mesh: %w", err)
		}
		details = append(details, fmt.Sprintf("mesh:%d", rules))
	}

	if st.MTLSFirewall != nil {
		allowed, err := relay.SyncMTLSFirewall(ctx, st.MTLSFirewall, a.Log)
		if err != nil {
			return nil, fmt.Errorf("reconcile mtls firewall: %w", err)
		}
		details = append(details, fmt.Sprintf("mtls:%d", allowed))
	}

	out.Detail = strings.Join(details, "; ")
	return out, nil
}

func (a *HostApplier) applyAWG(ctx context.Context, cs *agentv1.ContainerSpec, safeMerge bool) (agentv1.ContainerStatus, string, []agentv1.AdoptedPeer, error) {
	sc, err := awg.ParseServerConfig(cs.ServerConfig)
	if err != nil {
		return agentv1.ContainerStatus{}, "", nil, err
	}
	target := driver.NewTarget(sc.Container, "")
	res, err := awg.Sync(ctx, target, sc, cs.Peers, safeMerge)
	if err != nil {
		return agentv1.ContainerStatus{}, "", nil, err
	}
	st, _ := target.Status(ctx)
	if st == "" {
		st = "running"
	}
	detail := fmt.Sprintf("%s +%d/-%d peers", cs.Name, res.Added, res.Removed)
	return agentv1.ContainerStatus{Name: cs.Name, Status: st}, detail, res.ExternalPeers, nil
}

func (a *HostApplier) applyXray(ctx context.Context, cs *agentv1.ContainerSpec, safeMerge bool) (agentv1.ContainerStatus, string, []agentv1.AdoptedPeer, error) {
	sc, err := xray.ParseServerConfig(cs.ServerConfig)
	if err != nil {
		return agentv1.ContainerStatus{}, "", nil, err
	}
	target := driver.NewTarget(sc.Container, "xray")
	res, err := xray.Sync(ctx, target, sc, cs.Clients, safeMerge)
	if err != nil {
		return agentv1.ContainerStatus{}, "", nil, err
	}
	st, _ := target.Status(ctx)
	if st == "" {
		st = "running"
	}
	detail := fmt.Sprintf("%s +%d/-%d clients", cs.Name, res.Added, res.Removed)
	return agentv1.ContainerStatus{Name: cs.Name, Status: st}, detail, res.ExternalClients, nil
}

func collectD47Options(st *agentv1.DesiredState, dockerSafe bool) *audit.D47Options {
	opts := &audit.D47Options{
		DockerSafe:   dockerSafe,
		PublicDomain: st.PublicDomain,
		HasMTLS:      st.MTLSFirewall != nil && st.MTLSFirewall.Enabled,
	}
	if st.SetupAWG != nil && st.SetupAWG.ListenPort > 0 {
		opts.ExtraUDPPorts = append(opts.ExtraUDPPorts, st.SetupAWG.ListenPort)
	}
	for i := range st.Containers {
		cs := &st.Containers[i]
		if cs.Protocol == "awg" {
			if sc, err := awg.ParseServerConfig(cs.ServerConfig); err == nil && sc.ListenPort > 0 {
				opts.ExtraUDPPorts = append(opts.ExtraUDPPorts, sc.ListenPort)
			}
		} else if cs.Protocol == "xray" {
			var xcfg struct {
				ListenPort int `json:"listen_port"`
			}
			if json.Unmarshal(cs.ServerConfig, &xcfg) == nil && xcfg.ListenPort > 0 {
				opts.ExtraTCPPorts = append(opts.ExtraTCPPorts, xcfg.ListenPort)
			}
		}
	}
	for _, rl := range st.Relays {
		if rl.ListenPort <= 0 {
			continue
		}
		if rl.Protocol == "tcp" {
			opts.ExtraTCPPorts = append(opts.ExtraTCPPorts, rl.ListenPort)
		} else {
			opts.ExtraUDPPorts = append(opts.ExtraUDPPorts, rl.ListenPort)
		}
	}
	return opts
}
