// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

const (
	defaultAgentEnvPath = "/etc/nezia/agent.env"
	defaultAgentPKIDir  = "/etc/nezia/pki"
)

// RebindProbeFunc verifies connectivity and authentication against the target Control Plane.
type RebindProbeFunc func(ctx context.Context, cfg *agentv1.ClientConfig) error

func defaultRebindCP(ctx context.Context, spec *agentv1.RebindCPSpec) (string, error) {
	envPath, pkiDir := resolveActiveRebindPaths()
	return ApplyRebindCP(ctx, spec, envPath, pkiDir, defaultProbeRebindTarget)
}

func defaultProbeRebindTarget(ctx context.Context, cfg *agentv1.ClientConfig) error {
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cli, err := agentv1.NewClient(cfg)
	if err != nil {
		return err
	}
	_, _, err = cli.FetchDesiredState(pctx, "")
	if err != nil && !errors.Is(err, agentv1.ErrNotModified) {
		return err
	}
	return nil
}

// ApplyRebindCP executes fail-closed Zero-SSH Control Plane migration (F-03):
// 1. Probes NewURL with target token and mTLS certs BEFORE touching any disk files.
// 2. Backs up existing agent.env and PKI certs (.bak).
// 3. Atomically writes updated agent.env (preserving other env vars) and PKI files.
func ApplyRebindCP(ctx context.Context, spec *agentv1.RebindCPSpec, envPath, pkiDir string, probe RebindProbeFunc) (string, error) {
	if spec == nil || strings.TrimSpace(spec.NewURL) == "" {
		return "", errors.New("rebind_cp requires non-empty new_url")
	}
	if probe == nil {
		probe = defaultProbeRebindTarget
	}
	curEnv, envOrder := parseEnvFile(envPath)

	targetToken := strings.TrimSpace(spec.NewToken)
	if targetToken == "" {
		targetToken = firstEnvOrMap(curEnv, "NEZIA_AGENT_TOKEN")
	}
	if targetToken == "" {
		return "", errors.New("cannot determine agent token for target Control Plane probe")
	}

	probeCfg := &agentv1.ClientConfig{
		Endpoint:   strings.TrimSpace(spec.NewURL),
		NodeToken:  targetToken,
		CACertPath: firstEnvOrMap(curEnv, "NEZIA_CA_CERT", "NEZIA_AGENT_CA_CERT"),
		CertPath:   firstEnvOrMap(curEnv, "NEZIA_CLIENT_CERT", "NEZIA_AGENT_CLIENT_CERT"),
		KeyPath:    firstEnvOrMap(curEnv, "NEZIA_CLIENT_KEY", "NEZIA_AGENT_CLIENT_KEY"),
		Timeout:    10 * time.Second,
	}

	// Stage any new PEM material in a temp dir for pre-flight probing.
	var tmpDir string
	if spec.CACertPEM != "" || spec.ClientCertPEM != "" || spec.ClientKeyPEM != "" {
		var mkErr error
		tmpDir, mkErr = os.MkdirTemp("", "nezia-rebind-probe-*")
		if mkErr != nil {
			return "", fmt.Errorf("create probe temp dir: %w", mkErr)
		}
		defer func() { _ = os.RemoveAll(tmpDir) }()
		if spec.CACertPEM != "" {
			p := filepath.Join(tmpDir, "ca.crt")
			if err := os.WriteFile(p, []byte(spec.CACertPEM+"\n"), 0o600); err != nil {
				return "", err
			}
			probeCfg.CACertPath = p
		}
		if spec.ClientCertPEM != "" {
			p := filepath.Join(tmpDir, "agent.crt")
			if err := os.WriteFile(p, []byte(spec.ClientCertPEM+"\n"), 0o600); err != nil {
				return "", err
			}
			probeCfg.CertPath = p
		}
		if spec.ClientKeyPEM != "" {
			p := filepath.Join(tmpDir, "agent.key")
			if err := os.WriteFile(p, []byte(spec.ClientKeyPEM+"\n"), 0o600); err != nil {
				return "", err
			}
			probeCfg.KeyPath = p
		}
	}

	// Fail-closed: verify target CP responds 200/304 before mutating disk state.
	if err := probe(ctx, probeCfg); err != nil {
		return "", fmt.Errorf("probe %s failed (live config untouched): %w", probeCfg.Endpoint, err)
	}

	if err := persistRebindPKI(pkiDir, spec, curEnv); err != nil {
		return "", err
	}
	curEnv["NEZIA_ENDPOINT"] = probeCfg.Endpoint
	curEnv["NEZIA_AGENT_TOKEN"] = targetToken
	if _, hasLegacyEP := curEnv["NEZIA_AGENT_MP_ENDPOINT"]; hasLegacyEP {
		curEnv["NEZIA_AGENT_MP_ENDPOINT"] = probeCfg.Endpoint
	}

	if err := writeEnvAtomicWithBackup(envPath, curEnv, envOrder); err != nil {
		return "", fmt.Errorf("write updated agent.env: %w", err)
	}
	return "rebind_cp:" + probeCfg.Endpoint, nil
}

func (r *Runner) executeRebindCP(ctx context.Context, st *agentv1.DesiredState, rep *agentv1.Report) (detail string, shouldRestart bool, err error) {
	spec := st.RebindCP
	if spec == nil || spec.RequestID == "" || spec.RequestID == r.lastRebindReqID || r.cfg.RebindCP == nil {
		return "", false, nil
	}
	r.lastRebindReqID = spec.RequestID
	if r.log != nil {
		r.log.Info("executing fail-closed Zero-SSH Control Plane rebind", "req", spec.RequestID, "new_url", spec.NewURL)
	}
	detail, err = r.cfg.RebindCP(ctx, spec)
	if err != nil {
		rep.Health = agentv1.HealthError
		rep.ProvisioningResults = []agentv1.ProvisioningResult{{
			Generation: st.Generation,
			OK:         false,
			Detail:     "rebind-cp: " + err.Error(),
		}}
		return "", false, err
	}
	return detail, true, nil
}

func persistRebindPKI(pkiDir string, spec *agentv1.RebindCPSpec, env map[string]string) error {
	if spec.CACertPEM == "" && spec.ClientCertPEM == "" && spec.ClientKeyPEM == "" {
		return nil
	}
	if err := os.MkdirAll(pkiDir, 0o700); err != nil {
		return err
	}
	writeOne := func(envKey, filename, body string) error {
		if body == "" {
			return nil
		}
		dst := filepath.Join(pkiDir, filename)
		backupFileIfExists(dst)
		if err := atomicWriteFile(dst, []byte(body+"\n"), 0o600); err != nil {
			return err
		}
		env[envKey] = dst
		return nil
	}
	if err := writeOne("NEZIA_CA_CERT", "ca.crt", spec.CACertPEM); err != nil {
		return err
	}
	if err := writeOne("NEZIA_CLIENT_CERT", "agent.crt", spec.ClientCertPEM); err != nil {
		return err
	}
	return writeOne("NEZIA_CLIENT_KEY", "agent.key", spec.ClientKeyPEM)
}

func parseEnvFile(path string) (vals map[string]string, order []string) {
	vals = make(map[string]string)
	raw, err := os.ReadFile(path) //nolint:gosec // controlled agent env path
	if err != nil {
		return vals, order
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		k, v, ok := strings.Cut(t, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if _, seen := vals[k]; !seen {
			order = append(order, k)
		}
		vals[k] = strings.TrimSpace(v)
	}
	return vals, order
}

func writeEnvAtomicWithBackup(path string, vals map[string]string, order []string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	backupFileIfExists(path)
	written := make(map[string]bool, len(vals))
	var b strings.Builder
	for _, k := range order {
		if v, ok := vals[k]; ok {
			fmt.Fprintf(&b, "%s=%s\n", k, v)
			written[k] = true
		}
	}
	for _, k := range []string{"NEZIA_ENDPOINT", "NEZIA_AGENT_TOKEN", "NEZIA_CA_CERT", "NEZIA_CLIENT_CERT", "NEZIA_CLIENT_KEY"} {
		if !written[k] {
			if v, ok := vals[k]; ok && v != "" {
				fmt.Fprintf(&b, "%s=%s\n", k, v)
				written[k] = true
			}
		}
	}
	return atomicWriteFile(path, []byte(b.String()), 0o600)
}

func backupFileIfExists(path string) {
	if raw, err := os.ReadFile(path); err == nil { //nolint:gosec // backup of managed agent config
		_ = os.WriteFile(path+".bak", raw, 0o600)
	}
}

func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
