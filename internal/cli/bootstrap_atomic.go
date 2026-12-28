// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"github.com/NeziaProject/nezia/internal/core/domain"
	"github.com/NeziaProject/nezia/internal/core/fleet"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

// queueAtomicBootstrapOptions persists optional --ssh-port and --stealth-acl settings into
// the seeded SQLite state so nezia-agent applies them atomically on first reconcile (v1.12 §5).
func queueAtomicBootstrapOptions(
	ctx context.Context,
	dataDir, nodeID, ifaceName string,
	sshPort int,
	rawStealthACL string,
) error {
	needSSH := sshPort > 0
	needACL := strings.TrimSpace(rawStealthACL) != "" && strings.TrimSpace(ifaceName) != ""
	if !needSSH && !needACL {
		return nil
	}
	if needSSH && (sshPort < 1 || sshPort > 65535) {
		return fmt.Errorf("invalid --ssh-port %d (want 1..65535)", sshPort)
	}
	var normACL []string
	if needACL {
		parts := strings.FieldsFunc(rawStealthACL, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
		var err error
		normACL, err = fleet.NormalizeAllowedSources(parts)
		if err != nil {
			return fmt.Errorf("invalid --stealth-acl: %w", err)
		}
	}

	db, err := sqlite.Open(ctx, filepath.Join(dataDir, "nezia.db"))
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()

	if needACL && len(normACL) > 0 {
		raw, mErr := json.Marshal(normACL)
		if mErr != nil {
			return mErr
		}
		if err := db.UpsertSetting(ctx, &domain.SystemSetting{
			Key:   fleet.PendingInterfaceACLKey(nodeID, ifaceName),
			Value: string(raw),
		}); err != nil {
			return err
		}
	}
	if needSSH {
		gen, bErr := db.BumpNodeGeneration(ctx, nodeID)
		if bErr != nil {
			return bErr
		}
		spec := &fleet.SSHHardenSpec{
			RequestID: uuid.NewString(),
			SSHPort:   sshPort,
			TargetGen: gen,
		}
		raw, mErr := json.Marshal(spec)
		if mErr != nil {
			return mErr
		}
		if err := db.UpsertSetting(ctx, &domain.SystemSetting{
			Key:   fleet.SSHHardenSettingKey(nodeID),
			Value: string(raw),
		}); err != nil {
			return err
		}
	}
	return nil
}
