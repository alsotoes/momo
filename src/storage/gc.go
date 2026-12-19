package storage

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"log"
	"syscall"
	"time"

	"go.etcd.io/bbolt"
)

// GCConfig configures the garbage collector.
type GCConfig struct {
	// Interval is how often the GC sweeper runs.
	Interval time.Duration
	// TombstoneRetention is how long tombstones are kept before expiring.
	TombstoneRetention time.Duration
}

// DefaultGCConfig returns sensible defaults for the garbage collector.
func DefaultGCConfig() GCConfig {
	return GCConfig{
		Interval:           5 * time.Minute,
		TombstoneRetention: 24 * time.Hour,
	}
}

// StartGC launches the background garbage collector goroutine.
// It is safe to call at most once per CASStore instance — the sync.Once
// guard makes repeated invocations no-ops so multiple GC goroutines cannot
// be spawned (fix #638).
func (s *CASStore) StartGC(cfg GCConfig) {
	s.gcOnce.Do(func() {
		s.gcWG.Add(1)
		go s.gcLoop(cfg)
	})
}

func (s *CASStore) gcLoop(cfg GCConfig) {
	s.gcStarted.Store(1)
	defer s.gcWG.Done()
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CAS GC: gcLoop panic recovered: %v", r)
		}
	}()

	ticker := time.NewTicker(cfg.Interval)
	defer ticker.Stop()

	for {
		select {
		case <-s.gcDone:
			return
		case <-ticker.C:
			if err := s.runGC(cfg); err != nil {
				log.Printf("CAS GC: sweep error: %v", err)
			}
		}
	}
}

func (s *CASStore) runGC(cfg GCConfig) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CAS GC: runGC panic recovered: %v", r)
			err = fmt.Errorf("CAS GC panic: %w", syscall.EIO)
		}
	}()
	if err := s.sweepOrphanedBlobs(); err != nil {
		return err
	}
	err = s.sweepExpiredTombstones(cfg.TombstoneRetention)
	if err == nil {
		s.gcRuns.Add(1)
	}
	return err
}

// sweepOrphanedBlobs removes blob files and objects entries with RefCount=0.
// Blob deletions (which may involve network I/O for S3 backends) are performed
// OUTSIDE the bbolt write transaction to avoid blocking all db operations.
func (s *CASStore) sweepOrphanedBlobs() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var orphanedHashes []string
	var evictedBytes uint64
	var expiredPins []string
	now := time.Now().UnixNano()
	err := s.db.Update(func(tx *bbolt.Tx) error {
		expiredPins = expirePinsTx(tx, now)
		orphanedHashes, evictedBytes = collectOrphanedBlobs(tx)
		return nil
	})
	if err != nil {
		return err
	}
	for _, hash := range expiredPins {
		s.auditPin("ExpirePin", hash, "gc", "success")
	}

	s.deleteOrphanedBlobs(orphanedHashes)

	if len(orphanedHashes) > 0 {
		s.gcEvicted.Add(evictedBytes)
		log.Printf("CAS GC: removed %d orphaned blob(s) (%d bytes)", len(orphanedHashes), evictedBytes)
	}
	return nil
}

// collectOrphanedBlobs records and deletes RefCount<=0 object metadata inside
// the write transaction, returning the hashes and bytes to remove physically.
// Only 24-byte legacy metadata entries are scanned; decodeObjectMeta never
// errors for that fixed-size format.
func collectOrphanedBlobs(tx *bbolt.Tx) (orphanedHashes []string, evictedBytes uint64) {
	obj := tx.Bucket(bucketObjects)
	c := obj.Cursor()
	for k, v := c.First(); k != nil; k, v = c.Next() {
		meta, derr := decodeObjectMeta(v)
		if derr != nil || meta.RefCount > 0 {
			continue
		}
		hash := string(k)
		if isPinnedTx(tx, hash, time.Now().UnixNano()) {
			continue
		}
		orphanedHashes = append(orphanedHashes, hash)
		evictedBytes += uint64(max64(meta.Size, 0))
		if derr := obj.Delete([]byte(hash)); derr != nil {
			log.Printf("CAS GC: failed to delete metadata for blob %s: %v", hash, derr)
		}
	}
	return orphanedHashes, evictedBytes
}

// deleteOrphanedBlobs removes physical orphan blobs outside the bbolt tx,
// clearing access-heat state and counting evictions for telemetry.
func (s *CASStore) deleteOrphanedBlobs(hashes []string) {
	for _, hash := range hashes {
		s.RecordHeatEviction(hash)
		s.ClearAccessHeat(hash)
		if err := s.blobs.DeleteBlob(hash); err != nil {
			log.Printf("CAS GC: failed to remove blob %s: %v", hash, err)
		}
	}
}

// sweepExpiredTombstones removes tombstones older than the retention period.
func (s *CASStore) sweepExpiredTombstones(retention time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	cutoff := time.Now().Add(-retention).UnixNano()
	var expiredNames [][]byte

	err := s.db.Update(func(tx *bbolt.Tx) error {
		ts := tx.Bucket(bucketTombstones)
		c := ts.Cursor()
		for k, v := c.First(); k != nil; k, v = c.Next() {
			if len(v) < 8 {
				expiredNames = append(expiredNames, bytes.Clone(k))
				continue
			}
			deletedAt := int64(binary.BigEndian.Uint64(v[:8]))
			if deletedAt < cutoff {
				expiredNames = append(expiredNames, bytes.Clone(k))
			}
		}

		for _, name := range expiredNames {
			// 🔊 Log Delete failures instead of swallowing them; sweep
			// continues so one bad entry can't block the rest.
			if err := ts.Delete(name); err != nil {
				log.Printf("CAS GC: failed to delete expired tombstone for %q: %v", name, err)
			}
		}
		return nil
	})

	if len(expiredNames) > 0 {
		log.Printf("CAS GC: expired %d tombstone(s)", len(expiredNames))
	}
	return err
}

// GetTombstones returns all active tombstones (name -> deletion timestamp).
// This enables P2P nodes to exchange delete information for eventual consistency.
func (s *CASStore) GetTombstones() (map[string]int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	tombstones := make(map[string]int64)
	err := s.db.View(func(tx *bbolt.Tx) error {
		ts := tx.Bucket(bucketTombstones)
		if ts == nil {
			return nil
		}
		c := ts.Cursor()
		for k, v := c.First(); k != nil; k, v = c.Next() {
			if len(v) >= 8 {
				tombstones[string(k)] = int64(binary.BigEndian.Uint64(v[:8]))
			}
		}
		return nil
	})
	return tombstones, err
}

// ApplyTombstone records a tombstone for a name that was deleted on a remote peer.
// This is used during P2P tombstone exchange to propagate deletes.
func (s *CASStore) ApplyTombstone(name string, deletedAt int64) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Recovered from panic in ApplyTombstone: %v", r)
			err = fmt.Errorf("panic in ApplyTombstone: %v: %w", r, syscall.EIO)
		}
	}()

	s.mu.Lock()
	defer s.mu.Unlock()

	var orphanedHash string
	err = s.db.Update(func(tx *bbolt.Tx) error {
		ts := tx.Bucket(bucketTombstones)
		existing := ts.Get([]byte(name))
		if existing != nil {
			if len(existing) >= 8 {
				existingTs := int64(binary.BigEndian.Uint64(existing[:8]))
				if existingTs >= deletedAt {
					return nil
				}
			}
		}

		var buf [8]byte
		binary.BigEndian.PutUint64(buf[:], uint64(deletedAt))
		if err := ts.Put([]byte(name), buf[:]); err != nil {
			return err
		}

		ns := tx.Bucket(bucketNamespace)
		paths := tx.Bucket(bucketPaths)
		obj := tx.Bucket(bucketObjects)

		h := ns.Get([]byte(name))
		if h != nil {
			hash := string(h)
			if val := obj.Get([]byte(hash)); val != nil {
				decoded, err := decodeObjectMeta(val)
				if err != nil {
					return fmt.Errorf("failed to decode metadata for hash %s: %w", hash, err)
				}
				meta := decoded
				meta.RefCount--
				if meta.RefCount <= 0 {
					meta.RefCount = 0
					meta.DeletedAt = deletedAt
					// 🛡️ CVE-006: Mirror Delete's immediate-deletion intent. When
					// refcount reaches 0 the blob is orphaned; record it so we can
					// delete its content right after the transaction commits.
					orphanedHash = hash
				}
				if err := obj.Put([]byte(hash), meta.encode()); err != nil {
					return fmt.Errorf("metadata update error: %w", syscall.EIO)
				}
			}
		}
		if err := ns.Delete([]byte(name)); err != nil {
			return fmt.Errorf("namespace delete error: %w", err)
		}
		if err := paths.Delete([]byte(name)); err != nil {
			return fmt.Errorf("paths delete error: %w", err)
		}
		if err := tx.Bucket(bucketModTimes).Delete([]byte(name)); err != nil {
			return fmt.Errorf("modtime delete error: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}

	// 🛡️ CVE-006: Immediately delete blob content when refcount reaches 0, same
	// as CASStore.Delete. Performed outside the bbolt transaction to avoid
	// blocking all db operations during potential network I/O (S3 backends).
	if orphanedHash != "" {
		var pinned bool
		if perr := s.db.View(func(tx *bbolt.Tx) error {
			pinned = isPinnedTx(tx, orphanedHash, time.Now().UnixNano())
			return nil
		}); perr != nil || pinned {
			if pinned {
				log.Printf("AUDIT: GC pin retained orphaned blob %s", orphanedHash)
			}
			return nil
		}
		s.RecordHeatEviction(orphanedHash)
		s.ClearAccessHeat(orphanedHash)
		if delErr := s.blobs.DeleteBlob(orphanedHash); delErr != nil {
			log.Printf("AUDIT: Failed to delete orphaned blob %s: %v", orphanedHash, delErr)
		} else if metaErr := s.db.Update(func(tx *bbolt.Tx) error {
			return tx.Bucket(bucketObjects).Delete([]byte(orphanedHash))
		}); metaErr != nil {
			log.Printf("AUDIT: Failed to remove metadata for orphaned blob %s: %v", orphanedHash, metaErr)
		}
	}
	return nil
}

// max64 returns the larger of two int64 values. Avoids importing math or
// relying on Go 1.21+ builtin max for this package's Go compatibility floor.
func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
