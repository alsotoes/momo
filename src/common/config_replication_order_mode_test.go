package common

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func loadROConfig(t *testing.T, extra string) Configuration {
	t.Helper()
	content := validConfig + "\n[replication_order]\n" + extra
	tmpfile := filepath.Join(t.TempDir(), "momo.conf")
	if err := os.WriteFile(tmpfile, []byte(content), 0666); err != nil {
		t.Fatal(err)
	}
	cfg, err := GetConfig(tmpfile)
	if err != nil {
		t.Fatalf("GetConfig failed: %v", err)
	}
	return cfg
}

func TestGetConfig_ReplicationOrderModeDefaultsAndLegacy(t *testing.T) {
	base := loadROConfig(t, "").ReplicationOrder
	if base.Mode != ReplicationOrderModeOff || base.Enabled {
		t.Fatalf("default should be off: %+v", base)
	}
	if base.SampleEveryN != 1 {
		t.Fatalf("default sample_every_n = %d", base.SampleEveryN)
	}
	if base.MinScoreDelta != 0.05 || base.MaxOrderChanges != 3 || base.OrderChangeWindowSeconds != 3600 {
		t.Fatalf("unexpected guardrail defaults: %+v", base)
	}
	cases := []struct {
		name    string
		extra   string
		mode    string
		enabled bool
	}{
		{"legacy enabled", "enabled = true\n", ReplicationOrderModeAuto, true},
		{"warn", "mode = warn\n", ReplicationOrderModeWarn, true},
		{"observe_only alias", "mode = observe_only\n", ReplicationOrderModeWarn, true},
		{"auto", "mode = auto\n", ReplicationOrderModeAuto, true},
		{"off wins", "mode = off\nenabled = true\n", ReplicationOrderModeOff, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := loadROConfig(t, tc.extra).ReplicationOrder
			if got.Mode != tc.mode || got.Enabled != tc.enabled {
				t.Fatalf("mode=%q enabled=%v, want %q/%v", got.Mode, got.Enabled, tc.mode, tc.enabled)
			}
		})
	}
}

func TestGetConfig_ReplicationOrderModeOverrides(t *testing.T) {
	cfg := loadROConfig(t, "mode = auto\nmin_score_delta = 0.25\nmax_order_changes = 5\norder_change_window_seconds = 120\nsample_every_n = 4\n")
	ro := cfg.ReplicationOrder
	if ro.MinScoreDelta != 0.25 || ro.MaxOrderChanges != 5 || ro.OrderChangeWindowSeconds != 120 || ro.SampleEveryN != 4 {
		t.Fatalf("unexpected overrides: %+v", ro)
	}
	if !ro.IsAuto() || ro.IsWarn() {
		t.Fatalf("expected IsAuto true")
	}
	warn := loadROConfig(t, "mode = warn\n").ReplicationOrder
	if warn.IsAuto() || !warn.IsWarn() {
		t.Fatalf("expected IsWarn true")
	}
	zero := loadROConfig(t, "mode = auto\nmin_score_delta = 0\nmax_order_changes = 0\n").ReplicationOrder
	if zero.MinScoreDelta != 0 || zero.MaxOrderChanges != 0 {
		t.Fatalf("zero should disable guardrails: %+v", zero)
	}
}

func TestGetConfig_ReplicationOrderModeInvalid(t *testing.T) {
	cases := []struct {
		name  string
		extra string
		key   string
	}{
		{"bad mode", "mode = aggressive\n", "mode"},
		{"delta too high", "mode = auto\nmin_score_delta = 1.5\n", "min_score_delta"},
		{"delta negative", "mode = auto\nmin_score_delta = -0.1\n", "min_score_delta"},
		{"negative max changes", "mode = auto\nmax_order_changes = -1\n", "max_order_changes"},
		{"zero window", "mode = auto\norder_change_window_seconds = 0\n", "order_change_window_seconds"},
		{"zero sample", "mode = auto\nsample_every_n = 0\n", "sample_every_n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			content := validConfig + "\n[replication_order]\n" + tc.extra
			tmpfile := filepath.Join(t.TempDir(), "momo.conf")
			if err := os.WriteFile(tmpfile, []byte(content), 0666); err != nil {
				t.Fatal(err)
			}
			_, err := GetConfig(tmpfile)
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), tc.key) || !errors.Is(err, syscall.EINVAL) {
				t.Fatalf("expected EINVAL mentioning %s, got %v", tc.key, err)
			}
		})
	}
}
