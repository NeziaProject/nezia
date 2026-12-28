// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package uplink

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	defaultProbeTarget = "1.1.1.1:443"
	probeDialTimeout   = 3 * time.Second
	maxHandshakeAgeSec = 180
	baseProbeTable     = 1001
	probeRulePref      = 90
)

// probeMarkForIndex returns a unique SO_MARK whose low byte is 0x00 so it never
// collides with 0x10 (Smart Entry/uplink fwmark), 0x4e5a, or 0x4e5a4d54.
func probeMarkForIndex(idx int) uint32 {
	return 0x4e5a0000 | (uint32(idx+1) << 8) //nolint:gosec // idx is bounded by uplink list length (<64)
}

func probeTableForIndex(idx int) int {
	return baseProbeTable + idx
}

// ProbeResult captures a single health check measurement for an uplink interface.
type ProbeResult struct {
	OK               bool
	RTTMs            int
	LastHandshakeSec int64
	Err              string
}

// Prober checks the liveness and latency of a single backbone uplink.
type Prober interface {
	Probe(ctx context.Context, iface, target string) ProbeResult
}

// HostProber verifies active TCP connectivity pinned via SO_BINDTODEVICE (+ optional SO_MARK
// for Table = off policy routing) and checks AWG handshake freshness after dialing.
type HostProber struct {
	Runner    CommandRunner
	ProbeMark func(iface string) uint32
}

// Probe executes a bounded connectivity check pinned strictly to iface.
func (p *HostProber) Probe(ctx context.Context, iface, target string) ProbeResult {
	res := ProbeResult{}
	runner := p.Runner
	if runner == nil {
		runner = osCommandRunner{}
	}

	addr := strings.TrimSpace(target)
	if addr == "" {
		addr = defaultProbeTarget
	}
	if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(addr, "443")
	}

	var mark uint32
	if p.ProbeMark != nil {
		mark = p.ProbeMark(iface)
	}

	d := net.Dialer{
		Timeout: probeDialTimeout,
		Control: func(_, _ string, c syscall.RawConn) error {
			var sockErr error
			err := c.Control(func(fd uintptr) {
				if mark > 0 {
					if mErr := syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_MARK, int(mark)); mErr != nil {
						sockErr = mErr
						return
					}
				}
				sockErr = syscall.SetsockoptString(int(fd), syscall.SOL_SOCKET, syscall.SO_BINDTODEVICE, iface)
			})
			if err != nil {
				return err
			}
			return sockErr
		},
	}
	start := time.Now()
	conn, err := d.DialContext(ctx, "tcp4", addr)
	if err != nil {
		res.Err = err.Error()
		if hsAge, hasHS := readLatestHandshakeAge(ctx, runner, iface); hasHS {
			res.LastHandshakeSec = hsAge
		}
		return res
	}
	_ = conn.Close()
	res.RTTMs = max(int(time.Since(start).Milliseconds()), 1)

	// Read latest-handshakes AFTER DialContext so an idle tunnel has a chance to re-handshake (C-06).
	if hsAge, hasHS := readLatestHandshakeAge(ctx, runner, iface); hasHS {
		res.LastHandshakeSec = hsAge
		if hsAge > maxHandshakeAgeSec {
			res.Err = fmt.Sprintf("stale handshake (%ds > %ds)", hsAge, maxHandshakeAgeSec)
			return res
		}
	}
	res.OK = true
	return res
}

func readLatestHandshakeAge(ctx context.Context, runner CommandRunner, iface string) (int64, bool) {
	out, err := runner.Run(ctx, "awg", "show", iface, "latest-handshakes")
	if err != nil || out == "" {
		out, err = runner.Run(ctx, "wg", "show", iface, "latest-handshakes")
		if err != nil || out == "" {
			return 0, false
		}
	}
	now := time.Now().Unix()
	var newest int64
	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		ts, parseErr := strconv.ParseInt(fields[1], 10, 64)
		if parseErr == nil && ts > newest {
			newest = ts
		}
	}
	if newest == 0 {
		return 0, false
	}
	return max(now-newest, 0), true
}
