// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

type mcpToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func mcpObjSchema(props map[string]any, required ...string) map[string]any {
	if props == nil {
		props = map[string]any{}
	}
	s := map[string]any{mcpKeyType: mcpTypeObject, "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func mcpStrProp(desc string) map[string]any {
	if desc == "" {
		return map[string]any{mcpKeyType: mcpTypeString}
	}
	return map[string]any{mcpKeyType: mcpTypeString, "description": desc}
}

func (m *MCPServer) listTools() []mcpToolDef {
	bpProps := map[string]any{
		"yaml":      mcpStrProp(""),
		"preset":    mcpStrProp(""),
		mcpKeyNode:  mcpStrProp(""),
		"exit_node": mcpStrProp(""),
		"lan_cidr":  mcpStrProp(""),
		"home_ip":   mcpStrProp(""),
	}
	tools := []mcpToolDef{
		{
			Name:        "nezia_fleet_status",
			Description: "List all VPN nodes with roles, agent versions, sync status, peer counts, and security audit scores (read-only).",
			InputSchema: mcpObjSchema(nil),
		},
		{
			Name:        "nezia_fleet_doctor",
			Description: "Run the unified 6-stage zero-SSH fleet healthcheck (heartbeat, firewall, tunnels, uplinks, smart_entry, baseline).",
			InputSchema: mcpObjSchema(nil),
		},
		{
			Name:        "nezia_peer_list",
			Description: "List VPN peers across the fleet with optional search query q (read-only, never returns private keys).",
			InputSchema: mcpObjSchema(map[string]any{"q": mcpStrProp("Optional search filter by peer name or IP")}),
		},
		{
			Name:        "nezia_smart_entry_probe",
			Description: "Evaluate how a domain or IPv4 is routed (vpn/bypass/direct) on a Smart Entry node across active ULM catalogs and custom rules.",
			InputSchema: mcpObjSchema(map[string]any{
				mcpKeyNode: mcpStrProp("Entry node name or ID"),
				"domain":   mcpStrProp("Domain name or IPv4 to probe"),
			}, mcpKeyNode, "domain"),
		},
		{
			Name:        "nezia_blueprint_plan",
			Description: "Dry-run a declarative YAML blueprint or scenario preset (home-gateway|roam-lan-mesh|ru-entry-smart) and return planned diff.",
			InputSchema: mcpObjSchema(bpProps),
		},
	}
	if m.AllowWrite {
		tools = append(tools,
			mcpToolDef{
				Name:        "nezia_fleet_link",
				Description: "Create a one-step inter-node link (primary-exit, backup-exit, or mesh) with automatic Stealth ACL (write).",
				InputSchema: mcpObjSchema(map[string]any{
					"from_node":          mcpStrProp(""),
					"to_node":            mcpStrProp(""),
					"role":               map[string]any{mcpKeyType: mcpTypeString, "enum": []string{"primary-exit", "backup-exit", "mesh"}},
					"preset":             map[string]any{mcpKeyType: mcpTypeString, "enum": []string{"dtls", "quic"}},
					"priority":           map[string]any{mcpKeyType: "integer"},
					"create_infra_iface": map[string]any{mcpKeyType: "boolean"},
				}, "from_node", "to_node", "role"),
			},
			mcpToolDef{
				Name:        "nezia_blueprint_apply",
				Description: "Idempotently apply a declarative YAML blueprint or scenario preset (write).",
				InputSchema: mcpObjSchema(bpProps),
			},
			mcpToolDef{
				Name:        "nezia_uplink_switch",
				Description: "Switch an Entry node's active Multi-Exit uplink mode (auto or manual uplink name) (write).",
				InputSchema: mcpObjSchema(map[string]any{
					mcpKeyNode: mcpStrProp(""),
					"mode":     map[string]any{mcpKeyType: mcpTypeString, "enum": []string{"auto", "manual"}},
					"active":   mcpStrProp(""),
				}, mcpKeyNode),
			},
			mcpToolDef{
				Name:        "nezia_smart_entry_sync",
				Description: "Trigger an immediate ULM catalog download & table inet brain refresh on a Smart Entry node (write).",
				InputSchema: mcpObjSchema(map[string]any{mcpKeyNode: mcpStrProp("")}, mcpKeyNode),
			},
		)
	}
	return tools
}

func (m *MCPServer) dispatchTool(ctx context.Context, name string, args map[string]any) (res any, isErr bool) {
	strArg := func(k string) string {
		if v, ok := args[k].(string); ok {
			return strings.TrimSpace(v)
		}
		return ""
	}
	callAPI := func(method, path string, body any) (any, bool) {
		var out any
		if err := m.API.DoJSON(ctx, method, path, body, &out); err != nil {
			return map[string]any{mcpKeyError: err.Error()}, true
		}
		return out, false
	}

	switch name {
	case "nezia_fleet_status":
		return callAPI(http.MethodGet, "/api/v1/nodes", nil)
	case "nezia_fleet_doctor":
		return callAPI(http.MethodGet, "/api/v1/fleet/doctor", nil)
	case "nezia_peer_list":
		path := "/api/v1/peers?limit=200"
		if q := strArg("q"); q != "" {
			path += "&q=" + url.QueryEscape(q)
		}
		return callAPI(http.MethodGet, path, nil)
	case "nezia_smart_entry_probe":
		nodeID, _, err := m.API.ResolveNodeID(ctx, strArg(mcpKeyNode))
		if err != nil {
			return map[string]any{mcpKeyError: err.Error()}, true
		}
		return callAPI(http.MethodPost, "/api/v1/nodes/"+nodeID+"/smart-entry/probe", map[string]string{"domain": strArg("domain")})
	case "nezia_blueprint_plan":
		return callAPI(http.MethodPost, "/api/v1/fleet/blueprints/plan", args)
	case "nezia_fleet_link", "nezia_blueprint_apply", "nezia_uplink_switch", "nezia_smart_entry_sync":
		if !m.AllowWrite {
			return map[string]any{mcpKeyError: fmt.Sprintf("tool %q requires `nezia mcp -allow-write`", name)}, true
		}
		return m.dispatchWriteTool(ctx, name, strArg, args, callAPI)
	default:
		return map[string]any{mcpKeyError: "unknown tool: " + name}, true
	}
}

func (m *MCPServer) dispatchWriteTool(
	ctx context.Context,
	name string,
	strArg func(string) string,
	args map[string]any,
	callAPI func(string, string, any) (any, bool),
) (any, bool) {
	switch name {
	case "nezia_fleet_link":
		return callAPI(http.MethodPost, "/api/v1/fleet/links", args)
	case "nezia_blueprint_apply":
		return callAPI(http.MethodPost, "/api/v1/fleet/blueprints/apply", args)
	case "nezia_uplink_switch":
		nodeID, _, err := m.API.ResolveNodeID(ctx, strArg(mcpKeyNode))
		if err != nil {
			return map[string]any{mcpKeyError: err.Error()}, true
		}
		return callAPI(http.MethodPost, "/api/v1/nodes/"+nodeID+"/uplinks/switch", map[string]string{
			"mode":   strArg("mode"),
			"active": strArg("active"),
		})
	case "nezia_smart_entry_sync":
		nodeID, _, err := m.API.ResolveNodeID(ctx, strArg(mcpKeyNode))
		if err != nil {
			return map[string]any{mcpKeyError: err.Error()}, true
		}
		return callAPI(http.MethodPost, "/api/v1/nodes/"+nodeID+"/smart-entry/sync", nil)
	default:
		return map[string]any{mcpKeyError: "unknown write tool: " + name}, true
	}
}
