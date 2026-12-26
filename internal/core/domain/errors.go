// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

// Package domain defines pure Nezia 2.0 domain entities and sentinel errors.
package domain

import "errors"

// Sentinel errors shared across core services and storage adapters.
var (
	ErrNotFound        = errors.New("resource not found")
	ErrConflict        = errors.New("resource conflict")
	ErrInvalidInput    = errors.New("invalid input")
	ErrUnauthorized    = errors.New("unauthorized")
	ErrForbidden       = errors.New("forbidden")
	ErrTokenExpired    = errors.New("token expired or already consumed")
	ErrReplayDetected  = errors.New("replay detected")
	ErrExhaustedIPs    = errors.New("no free tunnel IP addresses in subnet")
	ErrInviteInvalid   = errors.New("invite link is invalid, expired, or revoked")
	ErrInviteExhausted = errors.New("invite usage limit reached")
)
