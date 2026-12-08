package sysmetrics

import "testing"

func TestSampleRange(t *testing.T) {
	cpu, ram := Sample()
	if cpu < 0 || cpu > 100 {
		t.Fatalf("expected cpu in [0,100], got %v", cpu)
	}
	if ram < 0 || ram > 100 {
		t.Fatalf("expected ram in [0,100], got %v", ram)
	}
}
