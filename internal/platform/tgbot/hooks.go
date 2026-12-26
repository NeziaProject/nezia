// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import "context"

// S3UploadSummary describes the outcome of a manual S3 backup upload triggered via Telegram.
type S3UploadSummary struct {
	Key       string
	Filename  string
	SizeBytes int
	Encrypted bool
	Pruned    int
}

// UpdatesSummary describes Control Plane release status for Telegram Updates view.
type UpdatesSummary struct {
	CurrentVersion  string
	LatestVersion   string
	UpdateAvailable bool
	CanOTA          bool
	OTANodeName     string
	UpgradePending  string
	UpgradeError    string
	ReleaseURL      string
	Status          string // ok | disabled | unreachable
}

// CPUpgradeResult describes a queued 1-Click Control Plane OTA job.
type CPUpgradeResult struct {
	NodeID        string
	NodeName      string
	TargetVersion string
	Generation    int64
}

// S3UploadFunc triggers an immediate Control Plane backup upload to S3.
type S3UploadFunc func(ctx context.Context) (*S3UploadSummary, error)

// UpdatesProviderFunc fetches the current Control Plane update status.
type UpdatesProviderFunc func(ctx context.Context, force bool) (*UpdatesSummary, error)

// CPUpgradeFunc queues a 1-Click Control Plane OTA upgrade to targetVersion (or latest if empty).
type CPUpgradeFunc func(ctx context.Context, targetVersion, actorID string) (*CPUpgradeResult, error)

// WithS3UploadHook attaches the Control Plane S3 backup uploader to the bot.
func WithS3UploadHook(fn S3UploadFunc) Option {
	return func(m *Manager) { m.s3Upload = fn }
}

// WithUpdatesProvider attaches the Control Plane update-check provider to the bot.
func WithUpdatesProvider(fn UpdatesProviderFunc) Option {
	return func(m *Manager) { m.updatesProvider = fn }
}

// WithCPUpgradeHook attaches the 1-Click Control Plane OTA trigger to the bot.
func WithCPUpgradeHook(fn CPUpgradeFunc) Option {
	return func(m *Manager) { m.cpUpgrade = fn }
}
