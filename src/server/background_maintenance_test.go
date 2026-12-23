package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/storage"
	"github.com/alsotoes/momo/src/transport"
)

// maintenanceDir gives a test a real directory outside t.TempDir(): the reaper
// owns the spill root it is handed, and letting the testing package remove a
// directory a goroutine is scanning made these tests flaky.
func maintenanceDir(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(os.TempDir(), "momo-bgtest-"+name)
	t.Cleanup(func() {
		transport.SetMultipartSpillRoot("")
		_ = os.RemoveAll(dir)
	})
	return dir
}

// waitForReaper blocks until the reaper loop has exited.
func waitForReaper(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("multipart reaper did not stop")
	}
}

// TestStartBackgroundMaintenanceWithoutStore proves the housekeeping entry point
// tolerates a nil store (no CAS retention loop) and still arms multipart expiry.
func TestStartBackgroundMaintenanceWithoutStore(t *testing.T) {
	cfg := common.Configuration{}
	cfg.Storage.MultipartUploadTTL = "1h"
	cfg.Audit.RetentionDays = 30 // no *storage.CASStore, so this loop is skipped

	ctx, cancel := context.WithCancel(context.Background())
	done := startBackgroundMaintenance(ctx, cfg, maintenanceDir(t, "without-store"), nil, nil)
	cancel()
	waitForReaper(t, done)

	if got := transport.MultipartTTLFromConfig(cfg.Storage.MultipartUploadTTL); got != time.Hour {
		t.Fatalf("TTL = %s, want 1h", got)
	}
}

// TestStartBackgroundMaintenanceDisabledTTL proves a zero TTL starts no reaper.
func TestStartBackgroundMaintenanceDisabledTTL(t *testing.T) {
	cfg := common.Configuration{}
	cfg.Storage.MultipartUploadTTL = "0"

	ctx, cancel := context.WithCancel(context.Background())
	done := startBackgroundMaintenance(ctx, cfg, maintenanceDir(t, "disabled"), nil, nil)
	cancel()
	waitForReaper(t, done)

	if got := transport.MultipartTTLFromConfig(cfg.Storage.MultipartUploadTTL); got != 0 {
		t.Fatalf("TTL = %s, want 0 (disabled)", got)
	}
}

// TestMultipartLifecycleResolverFor pins #1639: the daemon-side resolver reads
// the bucket's enabled AbortIncompleteMultipartUpload rule by prefix and fails
// open (no match) when the store has no such rule or is not a CASStore.
func TestMultipartLifecycleResolverFor(t *testing.T) {
	if fn := multipartLifecycleResolverFor(nil); fn != nil {
		t.Fatal("nil store must yield a nil resolver")
	}

	cs, err := storage.NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })

	resolver := multipartLifecycleResolverFor(cs)
	if resolver == nil {
		t.Fatal("CASStore must yield a resolver")
	}
	if _, ok := resolver("bucket", "any"); ok {
		t.Fatal("no lifecycle config must yield no match")
	}

	cfg := storage.LifecycleConfig{Rules: []storage.LifecycleRule{
		{ID: "disabled", Status: storage.LifecycleDisabled, Prefix: "tmp/", AbortIncompleteDays: 1},
		{ID: "abort", Status: storage.LifecycleEnabled, Prefix: "uploads/", AbortIncompleteDays: 3},
	}}
	if err := cs.SetBucketLifecycle("bucket", cfg); err != nil {
		t.Fatalf("set lifecycle: %v", err)
	}
	if days, ok := resolver("bucket", "uploads/a.bin"); !ok || days != 3 {
		t.Fatalf("resolver(uploads/a.bin) = %d,%v, want 3,true", days, ok)
	}
	if _, ok := resolver("bucket", "tmp/a.bin"); ok {
		t.Fatal("disabled rule must not match")
	}
	if _, ok := resolver("bucket", "other.bin"); ok {
		t.Fatal("non-matching prefix must not match")
	}
}
