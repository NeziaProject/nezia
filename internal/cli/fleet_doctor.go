// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/core/fleet"
)

// RunFleetDoctor implements `nezia doctor --fleet [--json] [--strict]` (v1.12 §3).
func RunFleetDoctor(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia doctor --fleet", flag.ContinueOnError)
	fs.SetOutput(stderr)
	_ = fs.Bool("fleet", true, "Run 6-stage diagnostics across the entire fleet via Control Plane API")
	asJSON := fs.Bool("json", false, "Output structured JSON report")
	strict := fs.Bool("strict", false, "Return exit code 1 on warnings as well as failures")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	apiCli, _, err := ResolveAPIClient("", "", "")
	if err != nil {
		NewPrinter(stderr).Err("%v", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	var rep fleet.DoctorReport
	if err := apiCli.DoJSON(ctx, http.MethodGet, "/api/v1/fleet/doctor", nil, &rep); err != nil {
		NewPrinter(stderr).Err("fleet doctor failed: %v", err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(&rep)
	} else {
		p := NewPrinter(stdout)
		p.Banner("Nezia Fleet Healthcheck (6-Stage)", fmt.Sprintf("status=%s pass=%d warn=%d fail=%d", strings.ToUpper(rep.Status), rep.Summary.Pass, rep.Summary.Warn, rep.Summary.Fail))
		for _, nr := range rep.Nodes {
			p.Step("%s (%s) — %s", nr.NodeName, nr.Role, strings.ToUpper(nr.Status))
			for _, ch := range nr.Checks {
				if ch.Status == fleet.DoctorSkip {
					continue
				}
				switch ch.Status {
				case fleet.DoctorPass:
					p.OK("[%s] %s: %s", ch.Stage, ch.Title, ch.Detail)
				case fleet.DoctorWarn:
					p.Warn("[%s] %s: %s", ch.Stage, ch.Title, ch.Detail)
					if ch.Hint != "" {
						p.KV("  hint", ch.Hint)
					}
				case fleet.DoctorFail:
					p.Err("[%s] %s: %s", ch.Stage, ch.Title, ch.Detail)
					if ch.Hint != "" {
						p.KV("  hint", ch.Hint)
					}
				}
			}
		}
	}
	if rep.Status == fleet.DoctorFail || (*strict && rep.Status == fleet.DoctorWarn) {
		return 1
	}
	return 0
}
