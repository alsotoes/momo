package storage

import (
	"fmt"
	"log"
	"path/filepath"
	"syscall"
	"time"

	"github.com/alsotoes/momo/src/common"
)

// NewStore creates a Store backed by the configured backend type.
// The backend is selected from cfg.Backend:
//   - "" or "local" (default): local filesystem with tiered directory layout
//   - "nfs": local filesystem on an NFS mount (functionally identical to "local")
//   - "s3": S3-compatible remote storage (Phase 4)
//   - "raw": raw block device (Phase 5)
//
// When encKeyHex is non-empty, the blob store is wrapped with
// EncryptedBlobStore (AES-GCM-256 server-side encryption at rest).
// Garbage collection is started automatically with the configured intervals.
// The bbolt metadata database is always stored locally in daemon.Data.
func NewStore(cfg common.ConfigurationStorage, daemon *common.Daemon, encKeyHex string) (Store, error) {
	s, _, err := buildCAS(cfg, daemon, encKeyHex)
	if err != nil {
		return nil, err
	}
	return s, nil
}

// NewStoreWithRebuild is like NewStore but additionally arms the R2 self-heal
// rebuild loop and survivor-set degraded-read fallback (Rule 74, #930) against
// the given cluster seam. A nil src leaves degraded read and the rebuild loop
// inert (single-node / legacy behavior); target is the replica count the loop
// restores (the daemon's configured replication factor). Interval, worker count
// and degraded-read toggle come from cfg (R2-G1).
func NewStoreWithRebuild(cfg common.ConfigurationStorage, daemon *common.Daemon, encKeyHex string, src RebuildSource, target int) (Store, error) {
	s, _, err := buildCAS(cfg, daemon, encKeyHex)
	if err != nil {
		return nil, err
	}
	if src != nil && target > 0 {
		s.StartRebuild(RebuildConfig{
			Interval:     time.Duration(cfg.RebuildInterval) * time.Second,
			Workers:      cfg.RebuildWorkers,
			Target:       target,
			Source:       src,
			DegradedRead: cfg.DegradedRead,
		})
	}
	return s, nil
}

// volumeDir is the on-disk root for the volume superblock layout (R-VS, #1128).
func volumeDir(daemon *common.Daemon) string {
	return filepath.Join(daemon.Data, "volumes")
}

// buildCAS constructs the CAS store, starts GC/scrub, and returns ownership of
// the underlying blobs so the caller can close them on downstream failure.
func buildCAS(cfg common.ConfigurationStorage, daemon *common.Daemon, encKeyHex string) (*CASStore, BlobStore, error) {
	var blobs BlobStore
	var err error

	switch cfg.Backend {
	case "", common.BackendLocal, common.BackendNFS:
		blobs, err = NewLocalBlobStore(daemon.Data)
	case common.BackendS3:
		blobs, err = NewS3BlobStore(cfg)
	case common.BackendRaw:
		blobs, err = NewRawBlobStore(cfg, daemon)
	case common.BackendVolume:
		blobs, err = NewVolumeBlobStore(volumeDir(daemon), cfg.VolumeSize)
	case common.BackendAdaptive:
		var volume *VolumeBlobStore
		volume, err = NewVolumeBlobStore(volumeDir(daemon), cfg.VolumeSize)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to initialize volume store: %w", err)
		}
		local, lerr := NewLocalBlobStore(daemon.Data)
		if lerr != nil {
			volume.Close()
			return nil, nil, fmt.Errorf("failed to initialize adaptive fallback store: %w", lerr)
		}
		blobs = NewAdaptiveBlobStore(volume, local, cfg.AdaptiveThreshold)
	default:
		return nil, nil, fmt.Errorf("unsupported storage backend %q: %w", cfg.Backend, syscall.EINVAL)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("failed to initialize %s blob store: %w", cfg.Backend, err)
	}

	// Wrap with server-side encryption at rest when enabled.
	if encKeyHex != "" {
		encBlobs, encErr := NewEncryptedBlobStore(blobs, encKeyHex)
		if encErr != nil {
			blobs.Close()
			return nil, nil, fmt.Errorf("failed to initialize encrypted blob store: %w", encErr)
		}
		blobs = encBlobs
	}

	// #1426: compression sits above encryption (compress plaintext, then
	// encrypt) so ciphertext is what the backend stores and reads invert both.
	if cfg.Compression == "gzip" {
		compBlobs, compErr := NewCompressedBlobStore(blobs, cfg, daemon.Data)
		if compErr != nil {
			_ = blobs.Close()
			return nil, nil, fmt.Errorf("failed to initialize compressed blob store: %w", compErr)
		}
		blobs = compBlobs
	}

	// R3 durability profile (#931): once a durability barrier is installed,
	// per-blob fsync in the local backend is disabled so the barrier owns
	// durability at the ack boundary (fsync / group-commit / none) instead of
	// double-fsyncing. An empty config value defaults to fsync.
	durabilityName := cfg.Durability
	if durabilityName == "" {
		durabilityName = DurabilityNameFSync
	}
	if t, ok := blobs.(interface{ SetSyncEnabled(bool) }); ok {
		t.SetSyncEnabled(false)
	}

	s, err := newCASStore(daemon.Data, blobs, WithDurability(durabilityName))
	if err != nil {
		return nil, blobs, err
	}
	if err := applyStoreLayoutConfig(s, cfg, encKeyHex); err != nil {
		_ = s.Close()
		return nil, blobs, err
	}

	gcInterval := time.Duration(cfg.GCInterval) * time.Second
	if gcInterval <= 0 {
		gcInterval = 5 * time.Minute
	}
	tombstoneRetention := time.Duration(cfg.TombstoneRetention) * time.Second
	if tombstoneRetention <= 0 {
		tombstoneRetention = 24 * time.Hour
	}
	if err := s.SetScrubDepth(cfg.ScrubDepth); err != nil {
		_ = s.Close()
		return nil, blobs, err
	}
	if cfg.MetadataSnapshotIntervalSeconds > 0 {
		s.StartMetadataSnapshots(time.Duration(cfg.MetadataSnapshotIntervalSeconds)*time.Second, cfg.MetadataSnapshotKeep)
	}
	s.StartGC(GCConfig{
		Interval:           gcInterval,
		TombstoneRetention: tombstoneRetention,
	})

	scrubInterval := time.Duration(cfg.ScrubInterval) * time.Second
	if scrubInterval <= 0 {
		scrubInterval = time.Hour
	}
	s.VerifyOnRead = cfg.VerifyOnRead
	s.StartScrub(ScrubConfig{Interval: scrubInterval})

	return s, blobs, nil
}

// applyInlineConfig arms inline small-blob storage only when no encryption or
// compression is active (composition rule #1462).
func applyInlineConfig(s *CASStore, cfg common.ConfigurationStorage, encKeyHex string) error {
	if cfg.InlineMaxSize <= 0 {
		return nil
	}
	if encKeyHex != "" || cfg.Compression == "gzip" {
		log.Printf("AUDIT: inline_max_size disabled because encryption/compression is enabled (#1462)")
		return nil
	}
	return s.SetInlineMaxSize(cfg.InlineMaxSize)
}

func applyStoreLayoutConfig(s *CASStore, cfg common.ConfigurationStorage, encKeyHex string) error {
	if cfg.LargeObjectStripeSize > 0 {
		if err := s.SetStripeSize(cfg.LargeObjectStripeSize); err != nil {
			return err
		}
	}
	return applyInlineConfig(s, cfg, encKeyHex)
}
