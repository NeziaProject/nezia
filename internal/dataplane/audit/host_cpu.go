// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package audit

import (
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

var cpuSampleState struct {
	mu    sync.Mutex
	valid bool
	total uint64
	idle  uint64
}

// ParseProcStatCPU parses the aggregate "cpu ..." line from /proc/stat into total and idle jiffies.
func ParseProcStatCPU(raw string) (total, idle uint64, ok bool) {
	for line := range strings.SplitSeq(raw, "\n") {
		f := strings.Fields(line)
		if len(f) < 5 || f[0] != "cpu" {
			continue
		}
		var vals [10]uint64
		n := min(len(f)-1, len(vals))
		for i := range n {
			v, err := strconv.ParseUint(f[i+1], 10, 64)
			if err != nil {
				return 0, 0, false
			}
			vals[i] = v
			total += v
		}
		idle = vals[3] + vals[4] // idle + iowait
		return total, idle, total > 0
	}
	return 0, 0, false
}

func sampleCPUPercent(loadAvg1 float64) float64 {
	if raw, err := os.ReadFile("/proc/stat"); err == nil {
		if total, idle, ok := ParseProcStatCPU(string(raw)); ok {
			cpuSampleState.mu.Lock()
			prevValid, prevTotal, prevIdle := cpuSampleState.valid, cpuSampleState.total, cpuSampleState.idle
			cpuSampleState.valid, cpuSampleState.total, cpuSampleState.idle = true, total, idle
			cpuSampleState.mu.Unlock()
			if prevValid && total > prevTotal && idle >= prevIdle {
				dTotal := float64(total - prevTotal)
				dBusy := float64((total - prevTotal) - (idle - prevIdle))
				pct := max(0, min(100, (dBusy/dTotal)*100))
				return math.Round(pct*10) / 10
			}
		}
	}
	if loadAvg1 <= 0 {
		return 0
	}
	cores := float64(max(runtime.NumCPU(), 1))
	pct := max(0, min(100, (loadAvg1/cores)*100))
	return math.Round(pct*10) / 10
}
