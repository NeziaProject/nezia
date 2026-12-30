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

func TestKeygenAndIPAM(t *testing.T) {
	t.Parallel()

	kp, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair: %v", err)
	}
	if len(kp.PrivateKey) != 44 || len(kp.PublicKey) != 44 || kp.PrivateKey == kp.PublicKey {
		t.Fatalf("unexpected keypair lengths: priv=%d pub=%d", len(kp.PrivateKey), len(kp.PublicKey))
	}
	psk, err := GenerateSymmetricKey()
	if err != nil || len(psk) != 44 {
		t.Fatalf("GenerateSymmetricKey: len=%d err=%v", len(psk), err)
	}

	ip, err := AllocateClientIP("10.8.1", []string{"10.8.1.2/32", "10.8.1.3/32, 192.168.1.0/24"})
	if err != nil || ip != "10.8.1.4/32" {
		t.Fatalf("AllocateClientIP: got %q err=%v", ip, err)
	}

	if _, sanErr := SanitizeWGValue("Jc", "4\n[Peer]"); !errors.Is(sanErr, domain.ErrInvalidInput) {
		t.Fatalf("expected injection error, got %v", sanErr)
	}

	cidrs, err := ValidateRoutedCIDRs("192.168.1.5/24, 10.20.0.0/16")
	if err != nil || cidrs != "192.168.1.0/24, 10.20.0.0/16" {
		t.Fatalf("ValidateRoutedCIDRs: got %q err=%v", cidrs, err)
	}
}

func TestAWG31RenderAndCascadeRelayTransform(t *testing.T) {
	t.Parallel()

	srvKP, _ := GenerateKeyPair()
	cliKP, _ := GenerateKeyPair()
	psk, _ := GenerateSymmetricKey()
	hpk, _ := GenerateSymmetricKey()

	params := AWGParams{
		EndpointHost:           "198.51.100.10", // RFC 5737 test fixture
		ListenPort:             45921,
		ServerPublicKey:        srvKP.PublicKey,
		SubnetPrefix:           "10.8.1",
		HeaderProtectionKey:    hpk,
		ContentPaddingAddition: "16",
		RandomTrailers:         "on",
		DisableCookies:         "on",
		S1:                     "41",
		S2:                     "41",
		S3:                     "41",
		S4:                     "41",
		I1:                     "<b 0xc000000001>",
	}

	conf, err := RenderClientConf(&params, cliKP.PrivateKey, psk, "10.8.1.2/32", true)
	if err != nil {
		t.Fatalf("RenderClientConf: %v", err)
	}
	for _, want := range []string{"MTU = 1340", "HeaderProtectionKey = " + hpk, "Endpoint = 198.51.100.10:45921", "PersistentKeepalive = 25"} {
		if !strings.Contains(conf, want) {
			t.Errorf("conf missing %q", want)
		}
	}

	uri, err := BuildAmneziaVPNURI(&params, conf, cliKP.PrivateKey, psk, "10.8.1.2/32", "Home Router")
	if err != nil {
		t.Fatalf("BuildAmneziaVPNURI: %v", err)
	}
	if !strings.HasPrefix(uri, "vpn://") || !FitsSingleQR(uri) {
		t.Fatalf("unexpected uri prefix or size: len=%d", len(uri))
	}

	// Universal mode rewrites hostName + sets cascade fields
	univURI, err := ApplyRelayToVPNURI(uri, "203.0.113.20", 44321, RelayModeUniversal)
	if err != nil {
		t.Fatalf("ApplyRelayToVPNURI universal: %v", err)
	}
	envU, err := DecodeAmneziaVPNURI(univURI)
	if err != nil {
		t.Fatalf("DecodeAmneziaVPNURI universal: %v", err)
	}
	if envU["hostName"] != "203.0.113.20" {
		t.Fatalf("universal mode should rewrite hostName, got %v", envU["hostName"])
	}

	// Cascade mode preserves origin hostName while populating cascade_endpoint/cascade_port (Amnis failover!)
	cascURI, err := ApplyRelayToVPNURI(uri, "203.0.113.20", 44321, RelayModeCascade)
	if err != nil {
		t.Fatalf("ApplyRelayToVPNURI cascade: %v", err)
	}
	envC, err := DecodeAmneziaVPNURI(cascURI)
	if err != nil {
		t.Fatalf("DecodeAmneziaVPNURI cascade: %v", err)
	}
	if envC["hostName"] != "198.51.100.10" {
		t.Fatalf("cascade mode must preserve origin hostName, got %v", envC["hostName"])
	}
	containers := envC["containers"].([]any)
	awg := containers[0].(map[string]any)["awg"].(map[string]any)
	if awg["cascade_endpoint"] != "203.0.113.20" || awg["cascade_port"] != "44321" {
		t.Fatalf("cascade fields mismatch: %+v", awg)
	}
	var last map[string]any
	if err := json.Unmarshal([]byte(awg["last_config"].(string)), &last); err != nil {
		t.Fatalf("parse last_config: %v", err)
	}
	if last["hostName"] != "198.51.100.10" || !strings.Contains(last["config"].(string), "Endpoint = 203.0.113.20:44321") {
		t.Fatalf("cascade last_config mismatch: %+v", last)
	}
}

func TestXrayClientSpecValidation(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		spec    XrayClientSpec
		wantErr bool
	}{
		{"vless ok", XrayClientSpec{Protocol: XrayVLESS, ID: "uuid-1", Flow: "xtls-rprx-vision"}, false},
		{"vmess missing id", XrayClientSpec{Protocol: XrayVMess}, true},
		{"trojan ok", XrayClientSpec{Protocol: XrayTrojan, Password: "pass"}, false},
		{"ss missing method", XrayClientSpec{Protocol: XrayShadowsocks, Password: "pass"}, true},
		{"ss ok", XrayClientSpec{Protocol: XrayShadowsocks, Method: "2022-blake3-aes-128-gcm", Password: "pass"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.spec.Validate()
			if (err != nil) != tc.wantErr {
				t.Errorf("Validate() err=%v wantErr=%v", err, tc.wantErr)
			}
		})
	}
}

func TestAWG31ConfUsesEnableAndRestart(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	writeAWGConfAndStart(&b, "parallel", "kernel", "awg0", "10.8.1", 443, map[string]string{"Jc": "5"})
	script := b.String()
	if strings.Contains(script, "systemctl enable --now awg-quick@") {
		t.Fatalf("expected separate enable + restart instead of enable --now:\n%s", script)
	}
	if !strings.Contains(script, "systemctl enable awg-quick@awg0\n") || !strings.Contains(script, "systemctl restart awg-quick@awg0\n") {
		t.Fatalf("expected both systemctl enable and restart for awg-quick@awg0:\n%s", script)
	}
}
