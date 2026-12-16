package common

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestGetConfig_PromotionAndCanaryDefaults(t *testing.T) {
	ro := loadStigmergyConfig(t, "mode = auto\n").ReplicationOrder
	if ro.PromotionPolicy != "promote_top" || ro.CanaryIntervalSeconds != 0 || ro.CanaryMode != -1 {
		t.Fatalf("unexpected defaults: %+v", ro)
	}
}

func TestGetConfig_PromotionAndCanaryOverrides(t *testing.T) {
	ro := loadStigmergyConfig(t, "mode = auto\npromotion_policy = follow_active\ncanary_interval_seconds = 30\ncanary_mode = 1\n").ReplicationOrder
	if ro.PromotionPolicy != "follow_active" || ro.CanaryIntervalSeconds != 30 || ro.CanaryMode != 1 {
		t.Fatalf("unexpected overrides: %+v", ro)
	}
}

func TestGetConfig_PromotionAndCanaryInvalid(t *testing.T) {
	cases := []struct{ name, extra, key string }{
		{"bad policy", "mode = auto\npromotion_policy = chaos\n", "promotion_policy"},
		{"negative canary interval", "mode = auto\ncanary_interval_seconds = -1\n", "canary_interval_seconds"},
		{"canary mode too high", "mode = auto\ncanary_mode = 9\n", "canary_mode"},
		{"canary mode too low", "mode = auto\ncanary_mode = -2\n", "canary_mode"},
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
