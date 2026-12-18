package common

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func configWithReplicationOrder(t *testing.T, order, roExtra string) (Configuration, error) {
	t.Helper()
	content := strings.Replace(validConfig, "replication_order = 2,3,1", "replication_order = "+order, 1)
	if roExtra != "" {
		content += "\n[replication_order]\n" + roExtra
	}
	tmpfile := filepath.Join(t.TempDir(), "momo.conf")
	if err := os.WriteFile(tmpfile, []byte(content), 0666); err != nil {
		t.Fatal(err)
	}
	return GetConfig(tmpfile)
}

func TestGetConfig_SizeBucketsRejectsOrderWithoutServerSideMode(t *testing.T) {
	orders := []string{"3", "3,0", "0"}
	for _, order := range orders {
		t.Run("order="+order, func(t *testing.T) {
			_, err := configWithReplicationOrder(t, order, "mode = auto\nsize_buckets = 1024\n")
			if err == nil {
				t.Fatal("expected EINVAL for size_buckets without Chain/Splay")
			}
			if !errors.Is(err, syscall.EINVAL) || !strings.Contains(err.Error(), "size_buckets") {
				t.Fatalf("expected EINVAL mentioning size_buckets, got %v", err)
			}
			if !strings.Contains(err.Error(), "Chain") || !strings.Contains(err.Error(), "Splay") {
				t.Fatalf("expected error to name Chain/Splay, got %v", err)
			}
		})
	}
}

func TestGetConfig_SizeBucketsAllowsMixedOrder(t *testing.T) {
	cfg, err := configWithReplicationOrder(t, "3,2,1", "mode = auto\nsize_buckets = 1024,4096\n")
	if err != nil {
		t.Fatalf("mixed order with buckets must load: %v", err)
	}
	if len(cfg.ReplicationOrder.SizeBuckets) != 2 || cfg.ReplicationOrder.SizeBuckets[0] != 1024 || cfg.ReplicationOrder.SizeBuckets[1] != 4096 {
		t.Fatalf("unexpected buckets: %v", cfg.ReplicationOrder.SizeBuckets)
	}
}

func TestGetConfig_SizeBucketsDisabledOrEmptyStillValid(t *testing.T) {
	cfg, err := configWithReplicationOrder(t, "3", "mode = off\nsize_buckets = 1024\n")
	if err != nil {
		t.Fatalf("disabled ordering must ignore buckets: %v", err)
	}
	if len(cfg.ReplicationOrder.SizeBuckets) != 0 {
		t.Fatalf("disabled ordering must leave buckets empty, got %v", cfg.ReplicationOrder.SizeBuckets)
	}
	cfg, err = configWithReplicationOrder(t, "3", "mode = auto\n")
	if err != nil {
		t.Fatalf("primary-splay-only order without buckets must load: %v", err)
	}
	if len(cfg.ReplicationOrder.SizeBuckets) != 0 {
		t.Fatalf("expected empty buckets, got %v", cfg.ReplicationOrder.SizeBuckets)
	}
}
