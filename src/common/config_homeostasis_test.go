package common

import "testing"

func TestLoadServerConfigHomeostasisThresholds(t *testing.T) {
	cfg, err := loadServerConfig(serverSection(t, ""))
	if err != nil {
		t.Fatalf("defaults: %v", err)
	}
	if cfg.HomeostasisModerateWater != 80 || cfg.HomeostasisCriticalWater != 90 ||
		cfg.HomeostasisModerateLimit != 50 || cfg.HomeostasisCriticalLimit != 25 {
		t.Fatalf("defaults = %+v", cfg)
	}

	cfg, err = loadServerConfig(serverSection(t, "homeostasis_moderate_water=60\nhomeostasis_critical_water=70\nhomeostasis_moderate_limit=70\nhomeostasis_critical_limit=40\n"))
	if err != nil {
		t.Fatalf("override: %v", err)
	}
	if cfg.HomeostasisModerateWater != 60 || cfg.HomeostasisCriticalWater != 70 ||
		cfg.HomeostasisModerateLimit != 70 || cfg.HomeostasisCriticalLimit != 40 {
		t.Fatalf("override = %+v", cfg)
	}

	bad := []string{
		"homeostasis_moderate_water=0\n",
		"homeostasis_critical_water=101\n",
		"homeostasis_moderate_water=90\nhomeostasis_critical_water=90\n",
		"homeostasis_moderate_limit=0\n",
		"homeostasis_critical_limit=60\nhomeostasis_moderate_limit=50\n",
	}
	for _, body := range bad {
		if _, err := loadServerConfig(serverSection(t, body)); err == nil {
			t.Fatalf("%q must be rejected", body)
		}
	}
}
