//go:build !linux && !windows && !darwin

package sysmetrics

func samplePlatform() (float64, float64) {
	return 0, 0
}
