// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package fleet

import "strconv"

func computeDesiredETag(ds *DesiredState) string {
	etag := strconv.FormatInt(ds.Generation, 10)
	if ds.State == "draining" {
		etag += "-draining"
	}
	if ds.HardeningProfile != "" {
		etag += "-hp-" + ds.HardeningProfile
	}
	if ds.PublicDomain != "" {
		etag += "-dom-" + shortJSONHash(ds.PublicDomain)
	}
	if ds.SafeMerge {
		etag += "-sm"
	}
	if ds.TargetAgentVersion != "" {
		etag += "-upg-" + ds.TargetAgentVersion
	}
	if ds.TargetControlPlaneVersion != "" {
		etag += "-cp-" + ds.TargetControlPlaneVersion
	}
	if ds.SetupAWG != nil {
		etag += "-awg-" + ds.SetupAWG.RequestID
	}
	if ds.HardenSSH != nil {
		etag += "-ssh-" + ds.HardenSSH.RequestID
	}
	if ds.MTLSFirewall != nil {
		etag += "-mtls-" + shortJSONHash(ds.MTLSFirewall)
	}
	if ds.MeshPolicy != nil {
		etag += "-mesh-" + shortJSONHash(ds.MeshPolicy)
	}
	if len(ds.PortACLs) > 0 {
		etag += "-acl-" + shortJSONHash(ds.PortACLs)
	}
	if len(ds.UntrustedVPNIfaces) > 0 {
		etag += "-uvpn-" + shortJSONHash(ds.UntrustedVPNIfaces)
	}
	if ds.RebindCP != nil {
		etag += "-rebind-" + ds.RebindCP.RequestID
	}
	if ds.Uplinks != nil {
		etag += "-up-" + shortJSONHash(ds.Uplinks)
	}
	if ds.SmartEntry != nil {
		etag += "-se-" + shortJSONHash(ds.SmartEntry)
	}
	if len(ds.Relays) > 0 {
		etag += "-rel-" + shortJSONHash(ds.Relays)
	}
	if len(ds.Containers) > 0 {
		etag += "-cnt-" + shortJSONHash(ds.Containers)
	}
	return etag
}
