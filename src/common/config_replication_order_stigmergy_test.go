package common

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func loadStigmergyConfig(t *testing.T, extra string) Configuration {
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

func TestGetConfig_StigmergyDefaults(t *testing.T) {
	ro := loadStigmergyConfig(t, "mode = auto\n").ReplicationOrder
	if ro.NodeLocalObservation || ro.GossipAggregation || ro.ScoreDecaySeconds != 0 || ro.PersistIntervalSeconds != 0 || len(ro.SizeBuckets) != 0 {
		t.Fatalf("unexpected defaults: %+v", ro)
	}
	if ro.ScoreDecayFactor != 0.1 {
		t.Fatalf("default decay factor = %v", ro.ScoreDecayFactor)
	}
}

func TestGetConfig_StigmergyOverrides(t *testing.T) {
	ro := loadStigmergyConfig(t, "mode = auto\nnode_local_observation = true\ngossip_aggregation = true\nscore_decay_seconds = 60\nscore_decay_factor = 0.25\npersist_interval_seconds = 30\nsize_buckets = 1024, 1048576\n").ReplicationOrder
	if !ro.NodeLocalObservation || !ro.GossipAggregation || ro.ScoreDecaySeconds != 60 || ro.ScoreDecayFactor != 0.25 || ro.PersistIntervalSeconds != 30 {
		t.Fatalf("unexpected overrides: %+v", ro)
	}
	if len(ro.SizeBuckets) != 2 || ro.SizeBuckets[0] != 1024 || ro.SizeBuckets[1] != 1048576 {
		t.Fatalf("unexpected buckets: %v", ro.SizeBuckets)
	}
}

func TestGetConfig_StigmergyInvalid(t *testing.T) {
	cases := []struct {
		name  string
		extra string
		key   string
	}{
		{"negative decay", "mode = auto\nscore_decay_seconds = -1\n", "score_decay_seconds"},
		{"zero factor", "mode = auto\nscore_decay_factor = 0\n", "score_decay_factor"},
		{"factor above one", "mode = auto\nscore_decay_factor = 1.1\n", "score_decay_factor"},
		{"negative persist", "mode = auto\npersist_interval_seconds = -1\n", "persist_interval_seconds"},
		{"non-numeric bucket", "mode = auto\nsize_buckets = abc\n", "size_buckets"},
		{"zero bucket", "mode = auto\nsize_buckets = 0,10\n", "size_buckets"},
		{"descending buckets", "mode = auto\nsize_buckets = 100,50\n", "size_buckets"},
		{"duplicate buckets", "mode = auto\nsize_buckets = 100,100\n", "size_buckets"},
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
