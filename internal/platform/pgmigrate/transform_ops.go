// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package pgmigrate

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/auth"
	"github.com/NeziaProject/nezia/internal/core/domain"
)

func transformTrafficSnapshots(src []V1TrafficSnapshot, now time.Time, plan *V2Plan, peerNodeByV1ID map[int64]string) {
	type bucketKey struct {
		nodeID string
		hour   int64
	}
	type agg struct {
		nodeID  string
		at      time.Time
		rx      int64
		tx      int64
		configs map[int64]bool
	}
	buckets := make(map[bucketKey]*agg)
	for i := range src {
		s := &src[i]
		nid, ok := peerNodeByV1ID[s.ConfigID]
		if !ok {
			continue
		}
		ts := parsePGTime(s.CapturedAt, now).UTC().Truncate(time.Hour)
		k := bucketKey{nodeID: nid, hour: ts.Unix()}
		cur := buckets[k]
		if cur == nil {
			cur = &agg{nodeID: nid, at: ts, configs: make(map[int64]bool)}
			buckets[k] = cur
		}
		cur.rx += s.RxBytes
		cur.tx += s.TxBytes
		cur.configs[s.ConfigID] = true
	}
	out := make([]domain.TrafficSnapshot, 0, len(buckets))
	for _, b := range buckets {
		out = append(out, domain.TrafficSnapshot{
			NodeID:      b.nodeID,
			TotalRx:     b.rx,
			TotalTx:     b.tx,
			ActivePeers: len(b.configs),
			CapturedAt:  b.at,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CapturedAt.Equal(out[j].CapturedAt) {
			return out[i].NodeID < out[j].NodeID
		}
		return out[i].CapturedAt.Before(out[j].CapturedAt)
	})
	plan.TrafficSnapshots = out
}

func transformAuditLogs(src []V1AuditLog, now time.Time, plan *V2Plan) {
	for i := range src {
		a := &src[i]
		plan.AuditLogs = append(plan.AuditLogs, domain.AuditLog{
			ActorID:   strconv.FormatInt(a.AdminID, 10),
			Contour:   "v1",
			Action:    strings.TrimSpace(a.Action),
			TargetID:  strings.TrimSpace(deref(a.TargetID)),
			Details:   cleanJSON(a.Details),
			CreatedAt: parsePGTime(a.CreatedAt, now),
		})
	}
}

func transformSettings(src []V1SystemSetting, sealer *auth.Sealer, opts TransformOptions, now time.Time, plan *V2Plan) error {
	seen := make(map[string]int, len(src)+3)
	upsert := func(s domain.SystemSetting) {
		if idx, ok := seen[s.Key]; ok {
			plan.Settings[idx] = s
			return
		}
		seen[s.Key] = len(plan.Settings)
		plan.Settings = append(plan.Settings, s)
	}
	for _, s := range src {
		key := strings.TrimSpace(s.Key)
		if key == "" {
			continue
		}
		upsert(domain.SystemSetting{Key: key, Value: s.Value, UpdatedAt: now})
	}
	if tok := strings.TrimSpace(opts.BotToken); tok != "" {
		if sealer == nil {
			return errors.New("cannot migrate telegram_bot_token without AES-256-GCM sealer")
		}
		sealed, err := sealer.Seal(tok)
		if err != nil {
			return fmt.Errorf("seal telegram_bot_token: %w", err)
		}
		upsert(domain.SystemSetting{Key: "telegram_bot_token", Value: sealed, Encrypted: true, UpdatedAt: now})
		upsert(domain.SystemSetting{Key: "telegram_bot_enabled", Value: "true", UpdatedAt: now})
	}
	if ids := strings.TrimSpace(opts.BotAdminIDs); ids != "" {
		upsert(domain.SystemSetting{Key: "telegram_bot_admin_ids", Value: ids, UpdatedAt: now})
	}
	return nil
}
