// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package agentv1

import "time"

// RegisterRequest announces the agent and any discovered instances for adopt-v1.
type RegisterRequest struct {
	AgentVersion   string            `json:"agent_version"`
	SchemaVersions []string          `json:"schema_versions"`
	Capabilities   []string          `json:"capabilities"`
	CPInstanceID   string            `json:"cp_instance_id,omitempty"`
	Adopted        []AdoptedInstance `json:"adopted,omitempty"`
}

// RegisterResponse is returned by the Management Plane on agent registration.
type RegisterResponse struct {
	NodeID              string `json:"node_id"`
	PollIntervalSeconds int64  `json:"poll_interval"`
}

// PollInterval converts PollIntervalSeconds to a time.Duration.
func (r *RegisterResponse) PollInterval() time.Duration {
	return time.Duration(r.PollIntervalSeconds) * time.Second
}
