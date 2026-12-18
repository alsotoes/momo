package common

import (
	"errors"
	"strings"
	"syscall"
	"testing"

	"gopkg.in/ini.v1"
)

func rebalanceHeatSection(t *testing.T, body string) *ini.Section {
	t.Helper()
	f := iniFile(t, "[rebalance]\n"+body)
	sec, err := f.GetSection("rebalance")
	if err != nil {
		t.Fatalf("GetSection: %v", err)
	}
	return sec
}

func TestLoadRebalanceConfig_AccessHeat(t *testing.T) {
	cfg, err := loadRebalanceConfig(rebalanceHeatSection(t, "enabled = true\n"))
	if err != nil {
		t.Fatalf("defaults: %v", err)
	}
	if cfg.AccessHeatEnabled {
		t.Fatal("access_heat_enabled must default false")
	}
	cfg, err = loadRebalanceConfig(rebalanceHeatSection(t, "enabled = true\naccess_heat_enabled = true\n"))
	if err != nil {
		t.Fatalf("enabled: %v", err)
	}
	if !cfg.AccessHeatEnabled {
		t.Fatal("access_heat_enabled=true not parsed")
	}
	_, err = loadRebalanceConfig(rebalanceHeatSection(t, "enabled = true\naccess_heat_enabled = maybe\n"))
	if err == nil || !errors.Is(err, syscall.EINVAL) || !strings.Contains(err.Error(), "access_heat_enabled") {
		t.Fatalf("expected EINVAL naming access_heat_enabled, got %v", err)
	}
}
