// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package uplink

import (
	"time"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

// Snapshot builds a thread-safe UplinksReport for the agent's /agent/v1/report payload.
func (w *Watchdog) Snapshot() *agentv1.UplinksReport {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.policy == nil {
		return nil
	}
	cutoff := time.Now().UTC().Add(-24 * time.Hour)
	failovers := 0
	for _, ts := range w.switchTimes {
		if ts.After(cutoff) {
			failovers++
		}
	}
	rep := &agentv1.UplinksReport{
		Enabled:          w.policy.Enabled,
		Mode:             w.policy.Mode,
		ActiveUplink:     w.active,
		KillSwitchActive: w.policy.Enabled && w.policy.KillSwitch && w.active == "",
		Failovers24h:     failovers,
		Uplinks:          make([]agentv1.UplinkStatus, 0, len(w.policy.Uplinks)),
	}
	if !w.lastSwitch.IsZero() {
		rep.LastSwitchAt = w.lastSwitch.Format(time.RFC3339)
	}
	for i := range w.policy.Uplinks {
		u := &w.policy.Uplinks[i]
		st := w.states[u.Name]
		item := agentv1.UplinkStatus{
			Name:       u.Name,
			ExitNodeID: u.ExitNodeID,
			Priority:   u.Priority,
			Active:     w.active == u.Name && w.active != "",
		}
		switch {
		case !u.Enabled:
			item.State = "disabled"
		case st == nil || !st.initialized:
			item.State = "provisioning"
		case st.healthy:
			item.State = "up"
		case u.Managed && u.ExitPeerID == "":
			item.State = "provisioning"
		default:
			item.State = "down"
		}
		if st != nil {
			item.RTTMs = st.rttMs
			item.LastHandshakeSec = st.lastHandshake
			item.PublicKey = st.publicKey
			item.LastError = st.lastErr
		}
		rep.Uplinks = append(rep.Uplinks, item)
	}
	return rep
}

func (w *Watchdog) selectActiveLocked(pol *agentv1.UplinksPolicy) string {
	if pol.Mode == "manual" && pol.ManualActive != "" {
		for i := range pol.Uplinks {
			u := &pol.Uplinks[i]
			if u.Name == pol.ManualActive && u.Enabled {
				if st := w.states[u.Name]; st != nil && st.healthy {
					return u.Name
				}
			}
		}
		return ""
	}
	for i := range pol.Uplinks {
		u := &pol.Uplinks[i]
		if !u.Enabled {
			continue
		}
		if st := w.states[u.Name]; st != nil && st.healthy {
			return u.Name
		}
	}
	return ""
}
