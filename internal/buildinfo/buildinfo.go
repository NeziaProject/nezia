// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package buildinfo holds release metadata injected via -ldflags at build time.
package buildinfo

import "fmt"

// Version, Commit, and Date are populated by GoReleaser / Taskfile -ldflags.
// Never hardcode release versions here (ADR-0011).
var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

// Summary returns a single-line human-readable version banner.
func Summary(binary string) string {
	return fmt.Sprintf("%s %s (commit=%s built=%s)", binary, Version, Commit, Date)
}
