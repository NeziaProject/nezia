// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/domain"
)

// RebindCPSpec carries a Zero-SSH Control Plane migration directive to a remote agent (F-03).
type RebindCPSpec struct {
	RequestID     string `json:"request_id"`
	NewURL        string `json:"new_url"`
	NewToken      string `json:"new_token,omitempty"`
	CACertPEM     string `json:"ca_cert_pem,omitempty"`
	ClientCertPEM string `json:"client_cert_pem,omitempty"`
	ClientKeyPEM  string `json:"client_key_pem,omitempty"`
	TargetGen     int64  `json:"-"`
}

type storedRebindCP struct {
	RebindCPSpec
	TargetGen int64 `json:"target_gen"`
}

// RebindCPSettingKey returns the system_settings key storing a pending CP rebind for nodeID.
func RebindCPSettingKey(nodeID string) string { return "rebind_cp:" + nodeID }

// ValidateRebindURL validates a target Control Plane endpoint URL for Zero-SSH agent rebind.
func ValidateRebindURL(raw string) (string, error) {
	uStr := strings.TrimSpace(raw)
	if uStr == "" || strings.ContainsAny(uStr, "\r\n\t ") {
		return "", fmt.Errorf("invalid new_url %q", raw)
	}
	u, err := url.Parse(uStr)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("invalid new_url %q", raw)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && !(scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost")) {
		return "", fmt.Errorf("rebind new_url must use https:// (got %q)", u.Scheme)
	}
	return strings.TrimRight(uStr, "/"), nil
}

// SaveRebindCP stores a pending Zero-SSH rebind directive (encrypted at rest when Sealer is configured).
func (s *Service) SaveRebindCP(ctx context.Context, nodeID string, spec *RebindCPSpec) error {
	payload := storedRebindCP{RebindCPSpec: *spec, TargetGen: spec.TargetGen}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	val := string(raw)
	if s.Sealer != nil {
		enc, sErr := s.Sealer.Seal(val)
		if sErr != nil {
			return fmt.Errorf("seal rebind_cp: %w", sErr)
		}
		val = "enc:" + enc
	}
	return s.Store.UpsertSetting(ctx, &domain.SystemSetting{
		Key:   RebindCPSettingKey(nodeID),
		Value: val,
	})
}

func (s *Service) pendingRebindCP(ctx context.Context, node *domain.Node) *RebindCPSpec {
	raw := s.settingValue(ctx, RebindCPSettingKey(node.ID))
	if raw == "" {
		return nil
	}
	if enc, ok := strings.CutPrefix(raw, "enc:"); ok {
		if s.Sealer == nil {
			return nil
		}
		dec, err := s.Sealer.Open(enc)
		if err != nil {
			return nil
		}
		raw = dec
	}
	var st storedRebindCP
	if err := json.Unmarshal([]byte(raw), &st); err != nil || st.RequestID == "" || st.NewURL == "" {
		return nil
	}
	if st.TargetGen > 0 && node.ReportedGeneration >= st.TargetGen {
		return nil
	}
	out := st.RebindCPSpec
	out.TargetGen = st.TargetGen
	return &out
}

func (s *Service) clearFinishedRebindCP(ctx context.Context, node *domain.Node, force bool) {
	raw := s.settingValue(ctx, RebindCPSettingKey(node.ID))
	if raw == "" {
		return
	}
	if force {
		_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: RebindCPSettingKey(node.ID), Value: ""})
		return
	}
	spec := s.pendingRebindCP(ctx, node)
	if spec == nil {
		_ = s.Store.UpsertSetting(ctx, &domain.SystemSetting{Key: RebindCPSettingKey(node.ID), Value: ""})
	}
}
