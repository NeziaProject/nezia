// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package audit

import (
	"fmt"
	"strconv"
	"strings"
)

func parseExistingDropIn(raw string) (passOff bool, port int) {
	seenPass := false
	seenPort := false
	for line := range strings.SplitSeq(raw, "\n") {
		f := strings.Fields(strings.TrimSpace(line))
		if len(f) < 2 || strings.HasPrefix(f[0], "#") {
			continue
		}
		key := strings.ToLower(f[0])
		if key == "passwordauthentication" && !seenPass {
			seenPass = true
			passOff = strings.EqualFold(f[1], "no")
		}
		if key == "port" && !seenPort {
			if p, err := strconv.Atoi(f[1]); err == nil && p >= 22 && p <= 65535 {
				seenPort = true
				port = p
			}
		}
	}
	return passOff, port
}

func renderMergedSSHDDropIn(prev string, disablePass bool, sshPort int) string {
	var doc strings.Builder
	doc.WriteString("# Managed by Nezia Zero-SSH Hardening\n")
	managed := make(map[string]struct{}, 6)
	if disablePass {
		for _, kv := range [][2]string{
			{"PasswordAuthentication", "no"},
			{"KbdInteractiveAuthentication", "no"},
			{"ChallengeResponseAuthentication", "no"},
			{"PubkeyAuthentication", "yes"},
			{"PermitRootLogin", "prohibit-password"},
		} {
			fmt.Fprintf(&doc, "%s %s\n", kv[0], kv[1])
			managed[strings.ToLower(kv[0])] = struct{}{}
		}
	}
	if sshPort > 0 {
		fmt.Fprintf(&doc, "Port %d\n", sshPort)
		managed["port"] = struct{}{}
	}
	seenExtra := make(map[string]struct{})
	for line := range strings.SplitSeq(prev, "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		f := strings.Fields(trim)
		if len(f) < 2 {
			continue
		}
		low := strings.ToLower(f[0])
		if _, isManaged := managed[low]; isManaged {
			continue
		}
		if _, dup := seenExtra[low]; dup {
			continue
		}
		seenExtra[low] = struct{}{}
		doc.WriteString(trim)
		doc.WriteByte('\n')
	}
	return doc.String()
}
