package common

import (
	"errors"
	"syscall"
	"testing"

	"gopkg.in/ini.v1"
)

func autoDrainSec(t *testing.T, body string) *ini.Section {
	t.Helper()
	f := iniFile(t, "[auto_drain]\n"+body)
	sec, err := f.GetSection("auto_drain")
	if err != nil {
		t.Fatalf("GetSection: %v", err)
	}
	return sec
}

func TestAutoDrainConfigDefaults(t *testing.T) {
	c, err := loadAutoDrainConfig(autoDrainSec(t, ""))
	if err != nil || c.Enabled || c.IntervalSeconds != 5 || c.DiskPercent != 95 || c.MemoryPercent != 90 ||
		c.GoroutineCount != 10000 || c.SustainSamples != 3 || c.CooldownSeconds != 300 || c.TimeoutSeconds != 30 {
		t.Fatalf("defaults: %+v err %v", c, err)
	}
}

func TestAutoDrainConfigValid(t *testing.T) {
	c, err := loadAutoDrainConfig(autoDrainSec(t, "enabled=true\ninterval_seconds=2\ndisk_percent=80\nmemory_percent=70\ngoroutine_count=500\nread_latency_ms=250\nsustain_samples=2\ncooldown_seconds=10\ntimeout_seconds=5\n"))
	if err != nil || !c.Enabled || c.IntervalSeconds != 2 || c.DiskPercent != 80 || c.MemoryPercent != 70 ||
		c.GoroutineCount != 500 || c.ReadLatencyMs != 250 || c.SustainSamples != 2 || c.CooldownSeconds != 10 || c.TimeoutSeconds != 5 {
		t.Fatalf("valid: %+v err %v", c, err)
	}
}

func TestAutoDrainConfigInvalid(t *testing.T) {
	cases := []string{
		"disk_percent=0\n", "disk_percent=101\n", "memory_percent=0\n", "memory_percent=101\n",
		"interval_seconds=0\n", "goroutine_count=0\n", "sustain_samples=0\n", "timeout_seconds=0\n",
		"cooldown_seconds=-1\n", "read_latency_ms=-1\n",
	}
	for _, body := range cases {
		if _, err := loadAutoDrainConfig(autoDrainSec(t, body)); err == nil || !errors.Is(err, syscall.EINVAL) {
			t.Errorf("%q: got %v, want EINVAL", body, err)
		}
	}
}
