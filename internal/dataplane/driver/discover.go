// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package driver

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
	"github.com/NeziaProject/nezia/internal/dataplane/xray"
)

// DiscoverAdopted scans Docker Amnezia/Nezia containers (AWG + Xray) and ALL host
// `/etc/amnezia/amneziawg/*.conf` interfaces for zero-downtime Nezia Lite adoption.
func DiscoverAdopted(ctx context.Context) []agentv1.AdoptedInstance {
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	out := make([]agentv1.AdoptedInstance, 0, 4)
	out = append(out, discoverDockerAdopted(cctx)...)
	out = append(out, discoverHostAdopted(cctx)...)
	return out
}

func discoverDockerAdopted(ctx context.Context) []agentv1.AdoptedInstance {
	raw, err := exec.CommandContext(ctx, "docker", "ps", "--format", "{{.Names}}").Output()
	if err != nil {
		return nil
	}
	var out []agentv1.AdoptedInstance
	for _, cname := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		cname = strings.TrimSpace(cname)
		switch cname {
		case "nezia-awg", "amnezia-awg3", "amnezia-awg2", "amnezia-awg":
			if inst, ok := inspectDockerAWG(ctx, cname); ok {
				out = append(out, inst)
			}
		case "amnezia-xray", "nezia-xray":
			if inst, ok := inspectDockerXray(ctx, cname); ok {
				out = append(out, inst)
			}
		}
	}
	return out
}

func inspectDockerAWG(ctx context.Context, cname string) (agentv1.AdoptedInstance, bool) {
	for _, cpath := range []string{"/opt/amnezia/awg/awg0.conf", "/opt/amnezia/awg/wg0.conf"} {
		confBytes, err := exec.CommandContext(ctx, "docker", "exec", cname, "cat", cpath).Output()
		if err != nil {
			continue
		}
		ctBytes, _ := exec.CommandContext(ctx, "docker", "exec", cname, "cat", "/opt/amnezia/awg/clientsTable").Output()
		pubBytes, _ := exec.CommandContext(ctx, "docker", "exec", cname, "cat", "/opt/amnezia/awg/wireguard_server_public_key.key").Output()

		iface, peers, subnet := ParseAWGFull(string(confBytes), string(ctBytes))
		for i := range peers {
			if peers[i].Interface == "" {
				peers[i].Interface = cname
			}
		}
		port, _ := strconv.Atoi(iface["ListenPort"])
		delete(iface, "ListenPort")
		ver, tool := detectVerTool(iface, cpath)
		return agentv1.AdoptedInstance{
			Container:    cname,
			Protocol:     "awg",
			Engine:       "docker",
			ConfigPath:   cpath,
			Tool:         tool,
			Version:      ver,
			ListenPort:   port,
			ServerPubKey: strings.TrimSpace(string(pubBytes)),
			SubnetPrefix: subnet,
			Interface:    iface,
			Peers:        peers,
		}, true
	}
	return agentv1.AdoptedInstance{}, false
}

func inspectDockerXray(ctx context.Context, cname string) (agentv1.AdoptedInstance, bool) {
	for _, cpath := range []string{"/opt/amnezia/xray/server.json", "/etc/xray/config.json"} {
		raw, err := exec.CommandContext(ctx, "docker", "exec", cname, "cat", cpath).Output()
		if err != nil {
			continue
		}
		proto, port, meta, clients, parseErr := xray.ParseServerJSON(raw)
		if parseErr != nil {
			continue
		}
		ctBytes, _ := exec.CommandContext(ctx, "docker", "exec", cname, "cat", "/opt/amnezia/xray/clientsTable").Output()
		pubBytes, _ := exec.CommandContext(ctx, "docker", "exec", cname, "cat", "/opt/amnezia/xray/xray_public.key").Output()
		sidBytes, _ := exec.CommandContext(ctx, "docker", "exec", cname, "cat", "/opt/amnezia/xray/xray_short_id.key").Output()
		uuidBytes, _ := exec.CommandContext(ctx, "docker", "exec", cname, "cat", "/opt/amnezia/xray/xray_uuid.key").Output()
		adminUUID := strings.TrimSpace(string(uuidBytes))

		names := ParseClientsTable(string(ctBytes))
		for i := range clients {
			if clients[i].ClientName == "" {
				clients[i].ClientName = names[clients[i].PublicKey]
			}
			if clients[i].ClientName == "" && adminUUID != "" && clients[i].PublicKey == adminUUID {
				clients[i].ClientName = "Admin [Xray]"
			}
			if clients[i].Interface == "" {
				clients[i].Interface = cname
			}
		}
		shortID := strings.TrimSpace(meta.ShortID)
		if shortID == "" {
			shortID = strings.TrimSpace(string(sidBytes))
		}
		ifaceMeta := map[string]string{
			"sni":         strings.TrimSpace(meta.SNI),
			"short_id":    shortID,
			"dest":        strings.TrimSpace(meta.Dest),
			"flow":        strings.TrimSpace(meta.Flow),
			"inbound_tag": strings.TrimSpace(meta.InboundTag),
		}
		return agentv1.AdoptedInstance{
			Container:    cname,
			Protocol:     "xray",
			Engine:       "docker",
			ConfigPath:   cpath,
			Tool:         "xray",
			Version:      proto,
			ListenPort:   port,
			ServerPubKey: strings.TrimSpace(string(pubBytes)),
			Interface:    ifaceMeta,
			Peers:        clients,
		}, true
	}
	return agentv1.AdoptedInstance{}, false
}

func discoverHostAdopted(ctx context.Context) []agentv1.AdoptedInstance {
	awgMatches, _ := filepath.Glob("/etc/amnezia/amneziawg/*.conf")
	wgMatches, _ := filepath.Glob("/etc/wireguard/*.conf")
	sort.Strings(awgMatches)
	sort.Strings(wgMatches)

	allPaths := make([]string, 0, len(awgMatches)+len(wgMatches))
	seenNames := make(map[string]bool, len(awgMatches)+len(wgMatches))
	for _, p := range append(awgMatches, wgMatches...) {
		ifaceName := strings.TrimSuffix(filepath.Base(p), ".conf")
		if ifaceName == "" || seenNames[ifaceName] {
			continue
		}
		seenNames[ifaceName] = true
		allPaths = append(allPaths, p)
	}
	if len(allPaths) == 0 {
		return nil
	}

	ctBytes, _ := os.ReadFile("/etc/amnezia/amneziawg/clientsTable")
	eng := string(DetectEngine(ctx))
	out := make([]agentv1.AdoptedInstance, 0, len(allPaths))

	for _, cpath := range allPaths {
		confBytes, readErr := os.ReadFile(cpath)
		if readErr != nil {
			continue
		}
		iface, peers, subnet := ParseAWGFull(string(confBytes), string(ctBytes))
		port, _ := strconv.Atoi(iface["ListenPort"])
		if port == 0 {
			continue
		}
		delete(iface, "ListenPort")
		ver, tool := detectVerTool(iface, cpath)
		ifaceName := strings.TrimSuffix(filepath.Base(cpath), ".conf")
		pubOut, _ := exec.CommandContext(ctx, tool, "show", ifaceName, "public-key").Output() //nolint:gosec // tool is validated "awg"|"wg"

		for i := range peers {
			peers[i].Interface = ifaceName
		}
		out = append(out, agentv1.AdoptedInstance{
			Container:    "host",
			Protocol:     "awg",
			Engine:       eng,
			ConfigPath:   cpath,
			Tool:         tool,
			Version:      ver,
			ListenPort:   port,
			ServerPubKey: strings.TrimSpace(string(pubOut)),
			SubnetPrefix: subnet,
			Interface:    iface,
			Peers:        peers,
		})
	}
	return out
}

func detectVerTool(iface map[string]string, cpath string) (ver, tool string) {
	if _, ok := iface["HeaderProtectionKey"]; ok {
		return "3.1", "awg"
	}
	if _, hasS3 := iface["S3"]; hasS3 || strings.Contains(cpath, "/amneziawg/") || strings.HasSuffix(cpath, "awg0.conf") {
		return "2.0", "awg"
	}
	if strings.HasPrefix(cpath, "/etc/wireguard/") {
		return "wg", "wg"
	}
	return "1.5", "wg"
}
