// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package logger provides structured logfmt logging aligned with Amnis standards.
package logger

// Canonical logfmt attribute keys across all Nezia packages.
const (
	KeyComponent     = "component"
	KeyCorrelationID = "correlation_id"
	KeyNode          = "node"
	KeyPeer          = "peer"
	KeyError         = "error"
	KeyDurationMS    = "duration_ms"
	KeyVersion       = "version"
)
