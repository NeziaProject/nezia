// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"strconv"
	"strings"
)

// CompareSemVer compares semantic version strings (e.g. "v2.0.0-rc.7" vs "v2.0.0").
// Returns -1 if a < b, 0 if equal, +1 if a > b.
func CompareSemVer(a, b string) int {
	pa, preA := parseSemVer(a)
	pb, preB := parseSemVer(b)
	for i := range 3 {
		if pa[i] < pb[i] {
			return -1
		}
		if pa[i] > pb[i] {
			return 1
		}
	}
	if preA == "" && preB == "" {
		return 0
	}
	if preA == "" {
		return 1 // release > prerelease
	}
	if preB == "" {
		return -1
	}
	return strings.Compare(preA, preB)
}

func parseSemVer(raw string) (nums [3]int, pre string) {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "v")
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = s[idx+1:]
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	for i := 0; i < len(parts) && i < 3; i++ {
		n, _ := strconv.Atoi(parts[i])
		nums[i] = n
	}
	return nums, pre
}
