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
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// RunPeer implements remote/local `nezia peer <list|export>` over the Control Plane API.
func RunPeer(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || isHelpArg(args[0]) {
		_, _ = fmt.Fprintln(stdout, "Usage: nezia peer <list|export> [flags]")
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	switch args[0] {
	case "list":
		return runPeerList(args[1:], stdout, stderr)
	case "export":
		return runPeerExport(args[1:], stdout, stderr)
	default:
		_, _ = fmt.Fprintf(stderr, "nezia peer: unknown subcommand %q (expected list|export)\n", args[0])
		return 2
	}
}

func runPeerList(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia peer list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "Output raw JSON")
	query := fs.String("q", "", "Optional search query")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	apiCli, _, err := ResolveAPIClient("", "", "")
	if err != nil {
		NewPrinter(stderr).Err("%v", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	path := "/api/v1/peers?limit=200"
	if q := strings.TrimSpace(*query); q != "" {
		path += "&q=" + url.QueryEscape(q)
	}
	var res struct {
		Peers []struct {
			ID            string `json:"id"`
			Name          string `json:"name"`
			NodeName      string `json:"node_name"`
			InterfaceName string `json:"interface_name"`
			AllowedIPs    string `json:"allowed_ips"`
			DeviceType    string `json:"device_type"`
			Status        string `json:"status"`
		} `json:"peers"`
		Total int `json:"total"`
	}
	if err := apiCli.DoJSON(ctx, http.MethodGet, path, nil, &res); err != nil {
		NewPrinter(stderr).Err("list peers failed: %v", err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(res)
		return 0
	}
	p := NewPrinter(stdout)
	p.Banner("VPN Peers", fmt.Sprintf("%d total", res.Total))
	for _, item := range res.Peers {
		p.KV(item.Name, fmt.Sprintf("id=%s node=%s iface=%s ip=%s role=%s status=%s",
			item.ID[:min(8, len(item.ID))], item.NodeName, defaultStr(item.InterfaceName, "primary"),
			item.AllowedIPs, defaultStr(item.DeviceType, "standard"), item.Status))
	}
	return 0
}

func runPeerExport(args []string, stdout, stderr io.Writer) int {
	var posRef string
	flagArgs := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		posRef = args[0]
		flagArgs = args[1:]
	}
	fs := flag.NewFlagSet("nezia peer export", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "vpn-uri", "Export format: vpn-uri | conf")
	showQR := fs.Bool("qr", false, "Render terminal ASCII QR code for vpn-uri")
	asJSON := fs.Bool("json", false, "Output JSON")
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	if posRef == "" && fs.NArg() > 0 {
		posRef = fs.Arg(0)
	}
	if strings.TrimSpace(posRef) == "" {
		_, _ = fmt.Fprintln(stderr, "Usage: nezia peer export <name|id> [-format vpn-uri|conf] [-qr] [-json]")
		return 2
	}
	apiCli, _, err := ResolveAPIClient("", "", "")
	if err != nil {
		NewPrinter(stderr).Err("%v", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	peerID, err := resolvePeerID(ctx, apiCli, posRef)
	if err != nil {
		NewPrinter(stderr).Err("%v", err)
		return 1
	}
	var detail struct {
		Peer struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"peer"`
		VPNURI     string `json:"vpn_uri"`
		ClientConf string `json:"client_conf"`
	}
	if err := apiCli.DoJSON(ctx, http.MethodGet, "/api/v1/peers/"+peerID, nil, &detail); err != nil {
		NewPrinter(stderr).Err("fetch peer detail: %v", err)
		return 1
	}
	wantFmt := strings.ToLower(strings.TrimSpace(*format))
	if wantFmt == "conf" || (*asJSON && detail.ClientConf == "") {
		// H-29: /api/v1/peers/{id} omits raw client_conf; fetch it from /api/v1/peers/{id}/conf.
		if confText, cErr := fetchPeerConfText(ctx, apiCli, peerID); cErr == nil {
			detail.ClientConf = confText
		} else if wantFmt == "conf" {
			NewPrinter(stderr).Err("fetch peer conf: %v", cErr)
			return 1
		}
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(detail)
		return 0
	}
	switch wantFmt {
	case "conf":
		_, _ = fmt.Fprintln(stdout, strings.TrimSpace(detail.ClientConf))
	case "vpn-uri", "uri":
		_, _ = fmt.Fprintln(stdout, detail.VPNURI)
		if *showQR && detail.VPNURI != "" {
			printTerminalQR(stdout, detail.Peer.Name, detail.VPNURI)
		}
	default:
		_, _ = fmt.Fprintf(stderr, "unsupported format %q (want vpn-uri|conf)\n", *format)
		return 2
	}
	return 0
}

func fetchPeerConfText(ctx context.Context, apiCli *APIClient, peerID string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiCli.BaseURL+"/api/v1/peers/"+peerID+"/conf", http.NoBody)
	if err != nil {
		return "", err
	}
	if apiCli.Token != "" {
		req.Header.Set("X-Service-Token", apiCli.Token)
	}
	res, err := apiCli.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(raw)))
	}
	return string(raw), nil
}

func resolvePeerID(ctx context.Context, apiCli *APIClient, ref string) (string, error) {
	var res struct {
		Peers []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"peers"`
	}
	if err := apiCli.DoJSON(ctx, http.MethodGet, "/api/v1/peers?limit=500", nil, &res); err != nil {
		return "", err
	}
	clean := strings.TrimSpace(ref)
	for _, p := range res.Peers {
		if p.ID == clean || strings.HasPrefix(p.ID, clean) || strings.EqualFold(p.Name, clean) {
			return p.ID, nil
		}
	}
	return "", fmt.Errorf("peer %q not found", ref)
}

func isLoopbackAPIURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	h := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if h == "localhost" {
		return true
	}
	ip, pErr := netip.ParseAddr(h)
	return pErr == nil && ip.Unmap().IsLoopback()
}
