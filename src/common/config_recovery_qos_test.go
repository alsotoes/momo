package common

import (
	"errors"
	"syscall"
	"testing"

	"gopkg.in/ini.v1"
)

func rqSec(t *testing.T, body string) *ini.Section {
	t.Helper()
	f := iniFile(t, "[recovery_qos]\n"+body)
	sec, err := f.GetSection("recovery_qos")
	if err != nil {
		t.Fatalf("GetSection: %v", err)
	}
	return sec
}

func TestRecoveryQoSConfigDefaults(t *testing.T) {
	c, err := loadRecoveryQoSConfig(rqSec(t, ""))
	if err != nil || c.Enabled || c.ScrubOpsPerSec != 0 || c.RebuildBytesPerSec != 0 || c.MaxConcurrency != 0 {
		t.Fatalf("defaults: %+v err %v", c, err)
	}
}

func TestRecoveryQoSConfigValid(t *testing.T) {
	c, err := loadRecoveryQoSConfig(rqSec(t, "enabled=true\nscrub_bytes_per_sec=1000\nscrub_ops_per_sec=10\nrebuild_bytes_per_sec=2000\nrebuild_ops_per_sec=20\nmax_concurrency=2\npause_latency_ms=100\nresume_latency_ms=50\ndisk_pause_percent=90\n"))
	if err != nil || !c.Enabled || c.ScrubBytesPerSec != 1000 || c.ScrubOpsPerSec != 10 || c.RebuildBytesPerSec != 2000 ||
		c.RebuildOpsPerSec != 20 || c.MaxConcurrency != 2 || c.PauseLatencyMs != 100 || c.ResumeLatencyMs != 50 || c.DiskPausePercent != 90 {
		t.Fatalf("valid: %+v err %v", c, err)
	}
}

func TestRecoveryQoSConfigInvalid(t *testing.T) {
	cases := []string{
		"scrub_bytes_per_sec=-1\n", "scrub_ops_per_sec=-1\n", "rebuild_bytes_per_sec=-1\n",
		"rebuild_ops_per_sec=-1\n", "max_concurrency=-1\n", "disk_pause_percent=101\n",
		"pause_latency_ms=-1\n", "resume_latency_ms=-1\n", "pause_latency_ms=10\nresume_latency_ms=20\n",
	}
	for _, body := range cases {
		if _, err := loadRecoveryQoSConfig(rqSec(t, body)); err == nil || !errors.Is(err, syscall.EINVAL) {
			t.Errorf("%q: %v", body, err)
		}
	}
}
