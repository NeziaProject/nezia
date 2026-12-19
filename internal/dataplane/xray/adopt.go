// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package xray

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

// RealityMeta captures public Xray Reality client connection parameters from server.json.
type RealityMeta struct {
	InboundTag string
	SNI        string
	ShortID    string
	Dest       string
	Flow       string
}

// ParseClientsFromServerJSON extracts existing Xray clients for Nezia Lite adopt-v1.
func ParseClientsFromServerJSON(raw []byte) (protocol string, port int, clients []agentv1.AdoptedPeer, err error) {
	protocol, port, _, clients, err = ParseServerJSON(raw)
	return protocol, port, clients, err
}

// ParseServerJSON extracts existing Xray clients and public Reality/inbound metadata from server.json.
func ParseServerJSON(raw []byte) (protocol string, port int, meta RealityMeta, clients []agentv1.AdoptedPeer, err error) {
	var doc map[string]any
	if unmarshalErr := json.Unmarshal(raw, &doc); unmarshalErr != nil {
		return "", 0, meta, nil, unmarshalErr
	}
	inbounds, ok := doc["inbounds"].([]any)
	if !ok || len(inbounds) == 0 {
		return "", 0, meta, nil, errors.New("server.json has no inbounds")
	}
	ib, ok := inbounds[0].(map[string]any)
	if !ok {
		return "", 0, meta, nil, errors.New("server.json inbounds[0] is not an object")
	}
	protocol, _ = ib["protocol"].(string)
	if p, isNum := ib["port"].(float64); isNum {
		port = int(p)
	}
	tag, _ := ib["tag"].(string)
	meta.InboundTag = tag
	if ss, okSS := ib["streamSettings"].(map[string]any); okSS {
		if rs, okRS := ss["realitySettings"].(map[string]any); okRS {
			meta.Dest, _ = rs["dest"].(string)
			if names, okN := rs["serverNames"].([]any); okN && len(names) > 0 {
				meta.SNI, _ = names[0].(string)
			}
			if sids, okS := rs["shortIds"].([]any); okS && len(sids) > 0 {
				meta.ShortID, _ = sids[0].(string)
			}
		}
	}
	settings, _ := ib["settings"].(map[string]any)
	if settings == nil {
		return strings.ToLower(protocol), port, meta, nil, nil
	}
	rawClients, _ := settings["clients"].([]any)
	for _, item := range rawClients {
		m, isObj := item.(map[string]any)
		if !isObj {
			continue
		}
		key := clientKey(m, strings.ToLower(protocol))
		if key == "" {
			continue
		}
		if meta.Flow == "" {
			if fl, okF := m["flow"].(string); okF && fl != "" {
				meta.Flow = fl
			}
		}
		email, _ := m["email"].(string)
		clients = append(clients, agentv1.AdoptedPeer{
			PublicKey:  key,
			ClientName: email,
			Protocol:   "xray",
			Interface:  tag,
		})
	}
	return strings.ToLower(protocol), port, meta, clients, nil
}
