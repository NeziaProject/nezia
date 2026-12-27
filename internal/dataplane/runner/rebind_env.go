// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package runner

import (
	"os"
	"path/filepath"
	"strings"
)

const legacyAgentEnvPath = "/etc/nezia-agent/agent.env"

// resolveActiveRebindPaths discovers the live agent.env and PKI directory used by
// nezia-agent.service (supporting both /etc/nezia/agent.env and legacy /etc/nezia-agent/agent.env, P0-3).
func resolveActiveRebindPaths() (envPath, pkiDir string) {
	envPath = detectActiveAgentEnvPath(agentUnitPath, defaultAgentEnvPath, legacyAgentEnvPath)
	pkiDir = defaultAgentPKIDir
	if ca := firstNonEmptyEnv("NEZIA_CA_CERT", "NEZIA_AGENT_CA_CERT"); ca != "" {
		pkiDir = filepath.Dir(ca)
	} else if filepath.Dir(envPath) != "" {
		pkiDir = filepath.Join(filepath.Dir(envPath), "pki")
	}
	return envPath, pkiDir
}

func detectActiveAgentEnvPath(unitPath, primaryEnv, legacyEnv string) string {
	if raw, err := os.ReadFile(unitPath); err == nil { //nolint:gosec // controlled systemd unit path
		if parsed := parseUnitEnvironmentFile(string(raw)); parsed != "" {
			return parsed
		}
	}
	if _, err := os.Stat(primaryEnv); err == nil {
		return primaryEnv
	}
	if _, err := os.Stat(legacyEnv); err == nil {
		return legacyEnv
	}
	return primaryEnv
}

func parseUnitEnvironmentFile(unitContent string) string {
	for line := range strings.SplitSeq(unitContent, "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, ";") {
			continue
		}
		k, v, ok := strings.Cut(t, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(k), "EnvironmentFile") {
			continue
		}
		p := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "-"))
		if p != "" {
			return p
		}
	}
	return ""
}

func firstEnvOrMap(m map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(m[k]); v != "" {
			return v
		}
	}
	return firstNonEmptyEnv(keys...)
}

func firstNonEmptyEnv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}
