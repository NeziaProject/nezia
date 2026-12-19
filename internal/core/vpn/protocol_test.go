// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

func TestExtraParamsRenderAndRejectInjection(t *testing.T) {
	t.Parallel()
	kp, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair: %v", err)
	}
	p := &AWGParams{
		EndpointHost:        "198.51.100.10",
		ListenPort:          5559,
		ServerPublicKey:     kp.PublicKey,
		HeaderProtectionKey: kp.PublicKey,
		ExtraParams: map[string]string{
			"MagicPaddingV4": "64-128",
			"QuicMask":       "on",
		},
	}
	conf, err := RenderClientConf(p, kp.PrivateKey, "", "10.8.0.2/32", true)
	if err != nil {
		t.Fatalf("RenderClientConf: %v", err)
	}
	if !strings.Contains(conf, "MagicPaddingV4 = 64-128\n") || !strings.Contains(conf, "QuicMask = on\n") {
		t.Fatalf("missing extra params in conf:\n%s", conf)
	}

	pBad := *p
	pBad.ExtraParams = map[string]string{"PrivateKey": "evil"}
	if _, err := RenderClientConf(&pBad, kp.PrivateKey, "", "10.8.0.2/32", false); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for reserved key override, got %v", err)
	}
}

func TestEvaluateNodeProtocolAndSemVer(t *testing.T) {
	t.Parallel()
	std := DefaultProtocolStandard()

	if CompareSemVer("v2.0.0-rc.7", "v2.0.0") >= 0 {
		t.Fatal("expected prerelease < release")
	}
	if CompareSemVer("v2.1.0", "v2.0.9") <= 0 {
		t.Fatal("expected 2.1.0 > 2.0.9")
	}
	if CompareSemVer("3.1.0", "3.1.0") != 0 {
		t.Fatal("expected equal versions")
	}

	okNode := &domain.Node{
		Role:            domain.NodeRoleEntry,
		Engine:          domain.EngineKernel,
		AWGClientParams: json.RawMessage(`{"HeaderProtectionKey":"abc","server_public_key":"pub"}`),
		LastAudit:       json.RawMessage(`{"system":{"awg_kmod_loaded":true,"awg_kmod_version":"3.1.2"}}`),
	}
	if ev := EvaluateNodeProtocol(okNode, &std); ev.Status != "current" || ev.Mode != "3.1-mode-a" {
		t.Fatalf("unexpected ok evaluation: %+v", ev)
	}

	legacyNode := &domain.Node{
		Role:            domain.NodeRoleStandalone,
		Engine:          domain.EngineDocker,
		AWGClientParams: json.RawMessage(`{"S3":"10","server_public_key":"pub"}`),
		LastAudit:       json.RawMessage(`{"system":{"awg_kmod_loaded":true,"awg_kmod_version":"2.0.1"}}`),
	}
	ev := EvaluateNodeProtocol(legacyNode, &std)
	if ev.Status != "legacy" || ev.Mode != "2.0" || len(ev.Advice) < 2 || ev.UpgradeHint == "" {
		t.Fatalf("unexpected legacy evaluation: %+v", ev)
	}
}
