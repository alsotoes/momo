package common

import (
	"errors"
	"strings"
	"syscall"
	"testing"
)

func TestLoadP2PConfig_PhiDefaultsAndValid(t *testing.T) {
	cfg, err := loadP2PConfig(p2pSection(t, "enabled = true\n"))
	if err != nil {
		t.Fatalf("defaults: %v", err)
	}
	if cfg.PhiAccrualMode != "off" || cfg.PhiWindowSize != 100 || cfg.PhiMinSamples != 8 || cfg.PhiThreshold != 8 {
		t.Fatalf("phi defaults = %q/%d/%d/%v", cfg.PhiAccrualMode, cfg.PhiWindowSize, cfg.PhiMinSamples, cfg.PhiThreshold)
	}
	cfg, err = loadP2PConfig(p2pSection(t, "enabled = true\nphi_accrual_mode = enforce\nphi_window_size = 32\nphi_min_samples = 4\nphi_threshold = 5.5\n"))
	if err != nil {
		t.Fatalf("valid: %v", err)
	}
	if cfg.PhiAccrualMode != "enforce" || cfg.PhiWindowSize != 32 || cfg.PhiMinSamples != 4 || cfg.PhiThreshold != 5.5 {
		t.Fatalf("phi values = %q/%d/%d/%v", cfg.PhiAccrualMode, cfg.PhiWindowSize, cfg.PhiMinSamples, cfg.PhiThreshold)
	}
}

func TestLoadP2PConfig_PhiInvalid(t *testing.T) {
	cases := []struct {
		name  string
		body  string
		field string
	}{
		{"mode", "enabled = true\nphi_accrual_mode = auto\n", "phi_accrual_mode"},
		{"window low", "enabled = true\nphi_window_size = 15\n", "phi_window_size"},
		{"window high", "enabled = true\nphi_window_size = 513\n", "phi_window_size"},
		{"window non-int", "enabled = true\nphi_window_size = big\n", "phi_window_size"},
		{"min low", "enabled = true\nphi_min_samples = 1\n", "phi_min_samples"},
		{"min high", "enabled = true\nphi_min_samples = 65\n", "phi_min_samples"},
		{"threshold low", "enabled = true\nphi_threshold = 0.5\n", "phi_threshold"},
		{"threshold high", "enabled = true\nphi_threshold = 21\n", "phi_threshold"},
		{"min above window", "enabled = true\nphi_window_size = 16\nphi_min_samples = 20\n", "phi_min_samples"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadP2PConfig(p2pSection(t, tc.body))
			if err == nil {
				t.Fatal("expected validation error")
			}
			if !errors.Is(err, syscall.EINVAL) || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("expected EINVAL naming %s, got %v", tc.field, err)
			}
		})
	}
}
