//go:build darwin

package sysmetrics

import (
	"context"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

func samplePlatform() (float64, float64) {
	return sampleDarwinCPU(), sampleDarwinRAM()
}

func sampleDarwinCPU() float64 {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	out, err := exec.CommandContext(ctx, "ps", "-A", "-o", "%cpu").Output()
	if err != nil {
		return 0
	}

	var total float64
	for _, line := range strings.Split(string(out), "\n") {
		s := strings.TrimSpace(line)
		if s == "" || s == "%CPU" {
			continue
		}
		if v, err := strconv.ParseFloat(s, 64); err == nil {
			total += v
		}
	}
	cores := float64(runtime.NumCPU())
	if cores <= 0 {
		cores = 1
	}
	return total / cores
}

func sampleDarwinRAM() float64 {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	memOut, err := exec.CommandContext(ctx, "sysctl", "-n", "hw.memsize").Output()
	if err != nil {
		return 0
	}
	totalBytes, err := strconv.ParseUint(strings.TrimSpace(string(memOut)), 10, 64)
	if err != nil || totalBytes == 0 {
		return 0
	}

	vmOut, err := exec.CommandContext(ctx, "vm_stat").Output()
	if err != nil {
		return 0
	}

	var pageSize uint64 = 4096
	var activePages, wiredPages, compressedPages uint64
	for _, line := range strings.Split(string(vmOut), "\n") {
		if strings.Contains(line, "page size of") {
			for _, f := range strings.Fields(line) {
				if v, err := strconv.ParseUint(f, 10, 64); err == nil && v >= 4096 {
					pageSize = v
					break
				}
			}
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		valStr := strings.TrimSuffix(strings.TrimSpace(parts[1]), ".")
		val, err := strconv.ParseUint(valStr, 10, 64)
		if err != nil {
			continue
		}
		switch strings.TrimSpace(parts[0]) {
		case "Pages active":
			activePages = val
		case "Pages wired down":
			wiredPages = val
		case "Pages occupied by compressor":
			compressedPages = val
		}
	}

	usedBytes := (activePages + wiredPages + compressedPages) * pageSize
	return float64(usedBytes) * 100.0 / float64(totalBytes)
}
