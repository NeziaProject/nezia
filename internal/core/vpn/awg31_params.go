// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// DefaultServerMTU is the PMTU-safe server MTU aligned with AWG 3.1 Mode A overhead (H-07).
const DefaultServerMTU = 1340

// orderedServerAWGParamKeys defines the canonical INI rendering order for [Interface].
var orderedServerAWGParamKeys = []string{
	"Jc", "Jmin", "Jmax",
	"S1", "S2", "S3", "S4",
	"H1", "H2", "H3", "H4",
	"HeaderProtectionKey",
	"ContentPaddingAddition",
	"RekeyAfterTime",
	"RekeyTimeout",
	"RejectAfterTime",
	"KeepaliveTimeout",
	"MaxHandshakeAttempts",
	"RandomTrailers",
	"DisableCookies",
	"I1", "I2", "I3", "I4", "I5",
}

// OrderedServerAWGParamKeys returns the canonical INI rendering order for AWG 3.1+ [Interface] keys.
func OrderedServerAWGParamKeys() []string {
	return append([]string(nil), orderedServerAWGParamKeys...)
}

// generateAWG31Params builds a unique per-node CSPRNG-randomized AWG 3.1+ Mode A parameter set (H-02).
func generateAWG31Params(hpk, i1 string) map[string]string {
	jc := randIntRange(4, 8)
	jmin := randIntRange(16, 64)
	jmax := randIntRange(160, 640)
	sVal := randIntRange(16, 56) // S1=S2=S3=S4 >= 12 required for RandomTrailers + HeaderProtectionKey
	padHi := randIntRange(32, 64)

	rekeyLo := randIntRange(95, 110)
	rekeyHi := rekeyLo + randIntRange(15, 25)
	timeoutLo := randIntRange(3, 5)
	timeoutHi := timeoutLo + randIntRange(2, 4)
	rejectLo := randIntRange(145, 165)
	rejectHi := rejectLo + randIntRange(20, 35)
	kaLo := randIntRange(5, 10)
	kaHi := kaLo + randIntRange(6, 12)
	attLo := randIntRange(14, 18)
	attHi := attLo + randIntRange(4, 7)

	sStr := strconv.Itoa(sVal)
	params := map[string]string{
		"Jc":                     strconv.Itoa(jc),
		"Jmin":                   strconv.Itoa(jmin),
		"Jmax":                   strconv.Itoa(jmax),
		"S1":                     sStr,
		"S2":                     sStr,
		"S3":                     sStr,
		"S4":                     sStr,
		"H1":                     "1",
		"H2":                     "2",
		"H3":                     "3",
		"H4":                     "4",
		"HeaderProtectionKey":    hpk,
		"ContentPaddingAddition": fmt.Sprintf("0-%d", padHi),
		"RekeyAfterTime":         fmt.Sprintf("%d-%d", rekeyLo, rekeyHi),
		"RekeyTimeout":           fmt.Sprintf("%d-%d", timeoutLo, timeoutHi),
		"RejectAfterTime":        fmt.Sprintf("%d-%d", rejectLo, rejectHi),
		"KeepaliveTimeout":       fmt.Sprintf("%d-%d", kaLo, kaHi),
		"MaxHandshakeAttempts":   fmt.Sprintf("%d-%d", attLo, attHi),
		"RandomTrailers":         "on",
		"DisableCookies":         "on",
		"I2":                     fmt.Sprintf("<r %d>", randIntRange(32, 120)),
		"I3":                     fmt.Sprintf("<t><r %d>", randIntRange(12, 24)),
		"I4":                     fmt.Sprintf("<rc %d>", randIntRange(12, 32)),
		"I5":                     fmt.Sprintf("<rd %d>", randIntRange(8, 20)),
	}
	if strings.TrimSpace(i1) != "" {
		params["I1"] = strings.TrimSpace(i1)
	}
	return params
}

// AWGParamsFromPlan constructs an exact client AWGParams matching a freshly generated server plan.
func AWGParamsFromPlan(plan *AWG31UpgradePlan, endpointHost, serverPub string) *AWGParams {
	if plan == nil {
		return &AWGParams{EndpointHost: endpointHost, ServerPublicKey: serverPub, MTU: DefaultClientMTU}
	}
	p := plan.Params
	return &AWGParams{
		EndpointHost:           endpointHost,
		ListenPort:             plan.ListenPort,
		ServerPublicKey:        serverPub,
		SubnetPrefix:           plan.SubnetPrefix,
		MTU:                    DefaultClientMTU,
		HeaderProtectionKey:    plan.HeaderProtectionKey,
		ContentPaddingAddition: p["ContentPaddingAddition"],
		RekeyAfterTime:         p["RekeyAfterTime"],
		RekeyTimeout:           p["RekeyTimeout"],
		RejectAfterTime:        p["RejectAfterTime"],
		KeepaliveTimeout:       p["KeepaliveTimeout"],
		MaxHandshakeAttempts:   p["MaxHandshakeAttempts"],
		RandomTrailers:         p["RandomTrailers"],
		DisableCookies:         p["DisableCookies"],
		Jc:                     p["Jc"],
		Jmin:                   p["Jmin"],
		Jmax:                   p["Jmax"],
		S1:                     p["S1"],
		S2:                     p["S2"],
		S3:                     p["S3"],
		S4:                     p["S4"],
		H1:                     p["H1"],
		H2:                     p["H2"],
		H3:                     p["H3"],
		H4:                     p["H4"],
		I1:                     p["I1"],
		I2:                     p["I2"],
		I3:                     p["I3"],
		I4:                     p["I4"],
		I5:                     p["I5"],
	}
}

func randIntRange(lo, hi int) int {
	if hi <= lo {
		return lo
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(hi-lo+1)))
	if err != nil {
		return lo
	}
	return lo + int(n.Int64())
}

// ExtractConfMTU returns the integer MTU from a rendered WireGuard/AWG [Interface] config, or 0.
func ExtractConfMTU(rawConf string) int {
	for line := range strings.SplitSeq(rawConf, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(strings.ToLower(trimmed), "[peer]") {
			break
		}
		k, v, ok := strings.Cut(trimmed, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(k), "MTU") {
			continue
		}
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 1200 && n <= 1500 {
			return n
		}
	}
	return 0
}
