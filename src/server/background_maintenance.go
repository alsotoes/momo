package server

import (
	"context"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/storage"
	"github.com/alsotoes/momo/src/transport"
)

// startBackgroundMaintenance launches the periodic housekeeping loops for this
// daemon: audit-log retention and expiry of incomplete S3 multipart uploads.
// Keeping them behind one call keeps the daemon constructor readable. It returns
// the multipart reaper's done channel so callers (and tests) can wait for a clean
// stop before tearing down the directories it touches.
func startBackgroundMaintenance(ctx context.Context, cfg common.Configuration, dataDir string, store storage.Store, collector *MetricsCollector) <-chan struct{} {
	if cs, ok := store.(*storage.CASStore); ok && cfg.Audit.RetentionDays > 0 {
		startAuditPruneLoop(ctx, cs, collector, cfg.Audit.RetentionDays)
	}
	// Issue #1361: an abandoned multipart upload otherwise pins its spooled
	// parts for the life of the daemon (and a daemon killed mid-upload leaves the
	// directory behind entirely). Parts live under the daemon's data dir, not a
	// shared temp directory, so the sweep only ever deletes what it created.
	transport.SetMultipartSpillRoot(dataDir)
	// #1639: per-bucket S3 lifecycle AbortIncompleteMultipartUpload rules
	// shorten the global multipart_upload_ttl for matching uploads.
	transport.SetMultipartLifecycleResolver(multipartLifecycleResolverFor(store))
	return transport.StartMultipartReaper(ctx, transport.MultipartTTLFromConfig(cfg.Storage.MultipartUploadTTL))
}

// multipartLifecycleResolverFor builds the AbortIncompleteMultipartUpload lookup
// from a CASStore's bucket lifecycle configurations (#1639). nil when the store
// is not a CASStore or lifecycle read fails (failing open to the global TTL).
func multipartLifecycleResolverFor(store storage.Store) func(bucket, key string) (int, bool) {
	cs, ok := store.(*storage.CASStore)
	if !ok {
		return nil
	}
	return func(bucket, key string) (int, bool) {
		cfg, found, err := cs.BucketLifecycle(bucket)
		if err != nil || !found {
			return 0, false
		}
		return cfg.AbortIncompleteDaysFor(key)
	}
}
