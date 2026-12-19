package common

import (
	"errors"
	"strings"
	"syscall"
	"testing"

	"gopkg.in/ini.v1"
)

func loadRedirectSection(t *testing.T, body string) *ini.Section {
	t.Helper()
	f := iniFile(t, "[load_redirect]\n"+body)
	sec, err := f.GetSection("load_redirect")
	if err != nil {
		t.Fatalf("GetSection: %v", err)
	}
	return sec
}

func TestLoadRedirectConfigDefaultsAndValid(t *testing.T) {
	cfg, err := loadLoadRedirectConfig(loadRedirectSection(t, ""))
	if err != nil {
		t.Fatalf("defaults: %v", err)
	}
	if cfg.Enabled || cfg.LocalDiskSaturated != 95 || cfg.LocalInflightSaturated != 1000 ||
		cfg.CooldownSeconds != 5 || cfg.CohesionRatio != 2.0 || cfg.CohesionMinPeers != 2 {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	cfg, err = loadLoadRedirectConfig(loadRedirectSection(t, "enabled=true\nlocal_disk_saturated=80\nlocal_inflight_saturated=50\ncooldown_seconds=2\ncohesion_ratio=1.5\ncohesion_min_peers=3\n"))
	if err != nil {
		t.Fatalf("valid: %v", err)
	}
	if !cfg.Enabled || cfg.LocalDiskSaturated != 80 || cfg.LocalInflightSaturated != 50 ||
		cfg.CooldownSeconds != 2 || cfg.CohesionRatio != 1.5 || cfg.CohesionMinPeers != 3 {
		t.Fatalf("unexpected parsed cfg: %+v", cfg)
	}
}

func TestLoadRedirectConfigInvalid(t *testing.T) {
	cases := []string{
		"local_disk_saturated=0\n",
		"local_disk_saturated=101\n",
		"local_inflight_saturated=0\n",
		"cooldown_seconds=-1\n",
		"cohesion_ratio=-1\n",
		"cohesion_ratio=101\n",
		"cohesion_min_peers=0\n",
	}
	for _, body := range cases {
		_, err := loadLoadRedirectConfig(loadRedirectSection(t, body))
		if err == nil || !errors.Is(err, syscall.EINVAL) {
			t.Errorf("body %q: expected EINVAL, got %v", body, err)
		}
	}
	_, err := loadLoadRedirectConfig(loadRedirectSection(t, "local_disk_saturated=101\n"))
	if !strings.Contains(err.Error(), "local_disk_saturated") {
		t.Fatalf("error must name key: %v", err)
	}
}
