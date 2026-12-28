// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package relay

import (
	"context"
	"log/slog"
	"strconv"
	"strings"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

type chainRef struct{ family, table, chain string }

func findDropForwardChains(ruleset string) []chainRef {
	var (
		chains     []chainRef
		fam, tbl   string
		chn        string
		inChain    bool
		isForward  bool
		policyDrop bool
	)
	flush := func() {
		if inChain && isForward && policyDrop && (fam == "ip" || fam == "inet") && tbl != "" && chn != "" {
			chains = append(chains, chainRef{family: fam, table: tbl, chain: chn})
		}
		inChain, isForward, policyDrop = false, false, false
	}
	for line := range strings.SplitSeq(ruleset, "\n") {
		trim := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trim, "table "):
			flush()
			if p := strings.Fields(trim); len(p) >= 3 {
				fam, tbl = p[1], p[2]
			}
		case strings.HasPrefix(trim, "chain "):
			flush()
			if p := strings.Fields(trim); len(p) >= 2 {
				chn = p[1]
				inChain = true
			}
		case inChain && trim == "}":
			flush()
		case inChain:
			if strings.Contains(trim, "hook forward") {
				isForward = true
			}
			if strings.Contains(trim, "policy drop") {
				policyDrop = true
			}
		}
	}
	flush()
	return chains
}

func removeForwardHooks(ctx context.Context, run Runner) {
	removeRulesByComment(ctx, run, forwardComment)
}

func removeRulesByComment(ctx context.Context, run Runner, comment string) {
	out, err := run.Run(ctx, "", "nft", "-a", "list", "ruleset")
	if err != nil {
		return
	}
	var fam, tbl, chn string
	for line := range strings.SplitSeq(string(out), "\n") {
		trim := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trim, "table "):
			chn = ""
			if p := strings.Fields(trim); len(p) >= 3 {
				fam, tbl = p[1], p[2]
			}
		case strings.HasPrefix(trim, "chain "):
			if p := strings.Fields(trim); len(p) >= 2 {
				chn = p[1]
			}
		case strings.Contains(trim, comment):
			if fam == "" || tbl == "" || chn == "" {
				continue
			}
			if _, after, ok := strings.Cut(trim, "# handle "); ok {
				fields := strings.Fields(after)
				if len(fields) == 0 {
					continue
				}
				_, _ = run.Run(ctx, "", "nft", "delete", "rule", fam, tbl, chn, "handle", fields[0])
			}
		}
	}
}

func applyForwardHooks(ctx context.Context, run Runner, rules []agentv1.RelayRule, log *slog.Logger) {
	removeForwardHooks(ctx, run)
	out, err := run.Run(ctx, "", "nft", "list", "ruleset")
	if err != nil {
		return
	}
	for _, c := range findDropForwardChains(string(out)) {
		_, _ = run.Run(ctx, "", "nft", "insert", "rule", c.family, c.table, c.chain,
			"ct", "state", "established,related", "counter", "accept", "comment", `"`+forwardComment+`"`)
		for _, r := range rules {
			if _, err := run.Run(ctx, "", "nft", "insert", "rule", c.family, c.table, c.chain,
				"ct", "status", "dnat", "ip", "daddr", strings.TrimSpace(r.TargetHost),
				r.Protocol, "dport", strconv.Itoa(r.TargetPort),
				"counter", "accept", "comment", `"`+forwardComment+`"`); err != nil && log != nil {
				log.Warn("failed to insert nft forward hook", "chain", c.chain, "error", err)
			}
		}
	}
}
