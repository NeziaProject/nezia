// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"testing"
)

func TestBuildClientParamsPreservesMTUAndExtraParams(t *testing.T) {
	t.Parallel()

	inst := &AdoptedInstanceInput{
		ListenPort:   443,
		ServerPubKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		SubnetPrefix: "10.8.1",
		Interface: map[string]string{
			"HeaderProtectionKey":    "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB=",
			"ContentPaddingAddition": "0-48",
			"MTU":                    "1340",
			"DNS":                    "9.9.9.9, 149.112.112.112",
			"FwMark":                 "0x4e5a",
			"Table":                  "auto",
			"FutureParamX":           "enabled",
		},
	}

	got := buildClientParams("198.51.100.10", inst)
	if mtu, ok := got["mtu"].(int); !ok || mtu != 1340 {
		t.Fatalf("expected parsed mtu=1340, got %#v", got["mtu"])
	}
	if got["dns1"] != "9.9.9.9" || got["dns2"] != "149.112.112.112" {
		t.Fatalf("expected parsed dns1/dns2, got %#v / %#v", got["dns1"], got["dns2"])
	}
	extra, ok := got["extra_params"].(map[string]string)
	if !ok || extra["FutureParamX"] != "enabled" {
		t.Fatalf("expected FutureParamX preserved despite MTU/FwMark, got %#v", got["extra_params"])
	}
	if _, leaked := extra["FwMark"]; leaked {
		t.Fatalf("server-only key FwMark must not leak into extra_params: %#v", extra)
	}
}
