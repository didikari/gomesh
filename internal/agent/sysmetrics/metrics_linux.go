//go:build linux

package sysmetrics

import (
	"os"
	"strconv"
	"strings"
	"sync"
)

var (
	linuxMu      sync.Mutex
	prevTotal    uint64
	prevIdle     uint64
	hasPrevStats bool
)

func samplePlatform() (float64, float64) {
	return sampleLinuxCPU(), sampleLinuxRAM()
}

func sampleLinuxCPU() float64 {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			return 0
		}
		var total, idle uint64
		for i := 1; i < len(fields); i++ {
			v, err := strconv.ParseUint(fields[i], 10, 64)
			if err != nil {
				continue
			}
			total += v
			// fields[4] = idle, fields[5] = iowait
			if i == 4 || i == 5 {
				idle += v
			}
		}

		linuxMu.Lock()
		defer linuxMu.Unlock()
		if !hasPrevStats {
			prevTotal = total
			prevIdle = idle
			hasPrevStats = true
			return 0
		}
		dTotal := total - prevTotal
		dIdle := idle - prevIdle
		prevTotal = total
		prevIdle = idle
		if dTotal == 0 {
			return 0
		}
		return float64(dTotal-dIdle) * 100.0 / float64(dTotal)
	}
	return 0
}

func sampleLinuxRAM() float64 {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	var memTotal, memAvailable, memFree uint64
	var hasAvailable bool
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		val, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			memTotal = val
		case "MemAvailable:":
			memAvailable = val
			hasAvailable = true
		case "MemFree:":
			memFree = val
		}
	}
	if memTotal == 0 {
		return 0
	}
	avail := memFree
	if hasAvailable {
		avail = memAvailable
	}
	return float64(memTotal-avail) * 100.0 / float64(memTotal)
}
