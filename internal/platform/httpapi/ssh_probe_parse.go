// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package httpapi

import (
	"strconv"
	"strings"
)

func parseProbeOutput(raw string) *SSHProbeResult {
	res := &SSHProbeResult{
		AmneziaContainers: []string{},
		HostAWGInterfaces: []string{},
	}
	for line := range strings.SplitSeq(raw, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch k {
		case "OS":
			res.OS = v
		case "KERNEL":
			res.Kernel = v
		case "CANDIDATE_KERNEL":
			if v != "" && v != "(none)" {
				res.CandidateKernel = v
			}
		case "KERNEL_HEADERS":
			switch v {
			case "1":
				res.KernelHeadersAvailable = new(true)
			case "0":
				res.KernelHeadersAvailable = new(false)
			}
		case "ARCH":
			res.Arch = v
		case "RAM_MB":
			res.RAMMB, _ = strconv.Atoi(v)
		case "AWG_KMOD":
			res.HasAWGKmod = v == "1"
		case "DOCKER":
			res.HasDocker = v == "1"
		case "AMNEZIA":
			res.AmneziaContainers = splitNonEmptyCSV(v)
		case "HOST_AWG":
			res.HostAWGInterfaces = splitNonEmptyCSV(v)
		case "AGENT":
			res.HasAgent = v == "1"
		}
	}
	switch {
	case len(res.AmneziaContainers) > 0:
		res.RecommendedEngine = "docker"
		res.RecommendedSafeMerge = true
	case res.HasAWGKmod || len(res.HostAWGInterfaces) > 0:
		res.RecommendedEngine = "kernel"
		res.RecommendedSafeMerge = len(res.HostAWGInterfaces) > 0
	case res.KernelHeadersAvailable != nil && !*res.KernelHeadersAvailable:
		res.RecommendedEngine = "userspace"
		res.RecommendedSafeMerge = false
	default:
		res.RecommendedEngine = "auto"
		res.RecommendedSafeMerge = false
	}
	return res
}

func splitNonEmptyCSV(s string) []string {
	if s == "" {
		return []string{}
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}
