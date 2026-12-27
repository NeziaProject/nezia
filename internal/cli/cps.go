// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"

	"github.com/NeziaProject/nezia/internal/core/vpn"
)

// RunCPSGen generates an offline RFC-valid AmneziaWG CPS I1 signature string.
func RunCPSGen(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia cps-gen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	preset := fs.String("preset", string(vpn.CPSPresetQUIC), "CPS mimicry preset (quic|dtls|dns|stun)")
	sni := fs.String("sni", "", "SNI / DNS hostname (default: random neutral global HTTP/3 domain)")
	asJSON := fs.Bool("json", false, "Output JSON object instead of raw I1 line")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	res, err := vpn.GenerateCPS(*preset, *sni)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "nezia cps-gen: %v\n", err)
		return 1
	}
	if res.Warning != "" && !*asJSON {
		_, _ = fmt.Fprintf(stderr, "WARNING: %s\n", res.Warning)
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(res); err != nil {
			_, _ = fmt.Fprintf(stderr, "encode json: %v\n", err)
			return 1
		}
		return 0
	}
	_, _ = fmt.Fprintln(stdout, res.I1)
	return 0
}
