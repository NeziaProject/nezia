// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package audit inspects host security baseline (D-47, including docker-safe mode),
// AmneziaWG 3.1+ protocol compliance (D-50), and system resource telemetry.
package audit

import (
	"encoding/base64"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	reCaseCheck = regexp.MustCompile(`(?i)^([ijhs]\d|jc|jmin|jmax)$`)
	reValidCase = regexp.MustCompile(`^([IHS]\d|Jc|Jmin|Jmax)$`)
	reSpan      = regexp.MustCompile(`^(\d+)(?:-(\d+))?$`)
	reLoneRand  = regexp.MustCompile(`^<r\s+\d+>$`)
	reHexTag    = regexp.MustCompile(`<b\s+0x([0-9a-fA-F]+)>`)
)

// DetectAWGMode classifies an [Interface] map into "3.1-mode-a", "3.1-mode-b", "2.0", "1.5", or "1.0".
func DetectAWGMode(k map[string]string) string {
	if _, ok := k["HeaderProtectionKey"]; ok {
		return "3.1-mode-a"
	}
	for _, key := range []string{"ContentPaddingAddition", "RekeyAfterTime", "RandomTrailers", "DisableCookies"} {
		if _, ok := k[key]; ok {
			return "3.1-mode-b"
		}
	}
	_, hasS3 := k["S3"]
	_, hasS4 := k["S4"]
	if hasS3 || hasS4 {
		return "2.0"
	}
	if _, hasI1 := k["I1"]; hasI1 {
		return "1.5"
	}
	return "1.0"
}

// LintAWGInterface validates an [Interface] map against the D-50 AWG 3.1+ Mode A standard.
func LintAWGInterface(k map[string]string) (errs, warnings []string) {
	for key := range k {
		if reCaseCheck.MatchString(key) && !reValidCase.MatchString(key) {
			errs = append(errs, fmt.Sprintf("key %q has wrong case and is ignored by parser", key))
		}
	}

	jc, errJc := strconv.Atoi(valOr(k, "Jc", "0"))
	jmin, errJmin := strconv.Atoi(valOr(k, "Jmin", "0"))
	jmax, errJmax := strconv.Atoi(valOr(k, "Jmax", "0"))
	if errJc != nil || errJmin != nil || errJmax != nil {
		return append(errs, "unparsable Jc/Jmin/Jmax"), warnings
	}
	if jc < 4 || jc > 12 {
		warnings = append(warnings, fmt.Sprintf("Jc=%d outside recommended 4..12", jc))
	}
	if jmin >= jmax || jmax > 1200 {
		errs = append(errs, fmt.Sprintf("need Jmin < Jmax <= 1200 (got %d, %d)", jmin, jmax))
	}

	s := make([]int, 4)
	for i := range 4 {
		v, err := strconv.Atoi(valOr(k, fmt.Sprintf("S%d", i+1), "0"))
		if err != nil {
			return append(errs, fmt.Sprintf("unparsable S%d", i+1)), warnings
		}
		s[i] = v
	}

	var hPairs [4][2]int64
	for i := range 4 {
		def := strconv.Itoa(i + 1)
		lo, hi, err := parseSpan(valOr(k, fmt.Sprintf("H%d", i+1), def))
		if err != nil {
			return append(errs, fmt.Sprintf("unparsable H%d", i+1)), warnings
		}
		hPairs[i] = [2]int64{lo, hi}
	}

	hErrs, hWarns := lintAWGModeAndHeaders(k, s, hPairs, jmax)
	errs = append(errs, hErrs...)
	warnings = append(warnings, hWarns...)

	i1Errs, i1Warns := lintI1Payload(strings.TrimSpace(k["I1"]))
	errs = append(errs, i1Errs...)
	warnings = append(warnings, i1Warns...)
	return errs, warnings
}

func lintI1Payload(i1 string) (errs, warnings []string) {
	switch {
	case i1 == "":
		warnings = append(warnings, "no I1 signature packet (vulnerable to UDP protocol fingerprinting)")
	case reLoneRand.MatchString(i1):
		errs = append(errs, "I1 is a lone <r N> random blob — use a real QUIC Initial capture")
	case totalStaticHexBytes(i1) < 100:
		warnings = append(warnings, "I1 has no real capture of >= 100 bytes")
	}
	if m := reHexTag.FindStringSubmatch(i1); len(m) == 2 {
		hexStr := strings.ToLower(m[1])
		// QUIC v1 Long Header: first byte 0xc0..0xcf followed by version 0x00000001 (RFC 9000 §14.1).
		if len(hexStr) >= 10 && hexStr[0] == 'c' && hexStr[2:10] == "00000001" {
			byteLen := len(hexStr) / 2
			if byteLen < 1200 {
				warnings = append(warnings, fmt.Sprintf("QUIC v1 Initial I1 is %d bytes (< 1200 B RFC 9000 §14.1 minimum — regenerate CPS I1)", byteLen))
			}
		}
	}
	return errs, warnings
}

func totalStaticHexBytes(i1 string) int {
	total := 0
	for _, m := range reHexTag.FindAllStringSubmatch(i1, -1) {
		if len(m) == 2 {
			total += len(m[1]) / 2
		}
	}
	return total
}

func lintAWGModeAndHeaders(k map[string]string, s []int, h [4][2]int64, jmax int) (errs, warnings []string) {
	if hpk, ok := k["HeaderProtectionKey"]; ok {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(hpk))
		if err != nil || len(raw) != 32 {
			errs = append(errs, "HeaderProtectionKey is not valid 32-byte base64")
		}
		if s[0] < 12 || s[1] < 12 || s[2] < 12 || s[3] < 12 {
			errs = append(errs, "Header Protection requires S1..S4 >= 12")
		}
		for i := range 4 {
			want := int64(i + 1)
			if h[i][0] != want || h[i][1] != want {
				warnings = append(warnings, "with HeaderProtectionKey keep H1..H4 = 1, 2, 3, 4")
				break
			}
		}
		if k["RandomTrailers"] == "on" && (s[0] != s[1] || s[1] != s[2] || s[2] != s[3]) {
			warnings = append(warnings, "RandomTrailers=on requires S1 = S2 = S3 = S4")
		}
		if _, hasRekey := k["RekeyAfterTime"]; !hasRekey {
			warnings = append(warnings, "RekeyAfterTime range not set (120s rekey rhythm exposed)")
		}
		cpa := strings.TrimSpace(k["ContentPaddingAddition"])
		if cpa == "" {
			warnings = append(warnings, "ContentPaddingAddition is missing on AWG 3.1 Mode A (packet-size variance reduced)")
		}
		if s[0] == 12 && jmax == 50 && cpa == "" {
			warnings = append(warnings, "legacy static AWG 3.1 defaults detected (S1=12, Jmax=50, no ContentPaddingAddition) — rotate to randomized per-node params")
		}
		return errs, warnings
	}

	mode := DetectAWGMode(k)
	if mode == "1.0" || mode == "1.5" || mode == "2.0" {
		errs = append(errs, fmt.Sprintf("UNSAFE legacy AmneziaWG %s (< 3.1): detectable by DPI and puts server IP and VDS at risk of blocking — migrate to AWG 3.1+ Mode A and disable this interface", mode))
	}
	warnings = append(warnings, "no HeaderProtectionKey: legacy/Mode B (incompatible with Amnis routers; upgrade to AWG 3.1 Mode A recommended)")
	for _, iv := range h {
		if iv[0] <= 4 {
			errs = append(errs, "H1..H4 within 1..4 without HeaderProtectionKey exposes plain WireGuard headers")
			break
		}
	}
	sorted := make([][2]int64, 4)
	copy(sorted, h[:])
	sort.Slice(sorted, func(i, j int) bool { return sorted[i][0] < sorted[j][0] })
	for i := range len(sorted) - 1 {
		if sorted[i][1] >= sorted[i+1][0] {
			errs = append(errs, "H1..H4 ranges overlap")
			break
		}
	}
	if s[0]+56 == s[1] {
		errs = append(errs, "S1 + 56 == S2 makes handshake init and response identical size")
	}
	return errs, warnings
}

func parseSpan(val string) (lo, hi int64, err error) {
	m := reSpan.FindStringSubmatch(strings.TrimSpace(val))
	if m == nil {
		return 0, 0, fmt.Errorf("invalid range %q", val)
	}
	lo, err = strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return 0, 0, err
	}
	hi = lo
	if m[2] != "" {
		hi, err = strconv.ParseInt(m[2], 10, 64)
		if err != nil {
			return 0, 0, err
		}
	}
	return lo, hi, nil
}

func valOr(m map[string]string, k, def string) string {
	if v, ok := m[k]; ok && v != "" {
		return v
	}
	return def
}
