package sysmetrics

// Sample returns the host system's current CPU usage percentage and RAM usage percentage, clamped to [0, 100].
func Sample() (cpuPercent float64, ramPercent float64) {
	cpuPercent, ramPercent = samplePlatform()
	return clampPercent(cpuPercent), clampPercent(ramPercent)
}

func clampPercent(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}
