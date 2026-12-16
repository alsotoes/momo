package replication_order

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	bolt "go.etcd.io/bbolt"
)

const replicationModePerfBucket = "replication_mode_perf"

// Store persists replication-order stats in a BoltDB bucket named
// replication_mode_perf (#1475), following the adaptive-threshold store.
type Store struct {
	db *bolt.DB
}

// OpenStore opens or creates the BoltDB at path.
func OpenStore(path string) (*Store, error) {
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, fmt.Errorf("create replication order store dir: %w", err)
		}
	}
	db, err := bolt.Open(path, 0600, &bolt.Options{Timeout: 2 * time.Second})
	if err != nil {
		return nil, fmt.Errorf("open replication order store: %w", err)
	}
	if err := db.Update(func(tx *bolt.Tx) error {
		_, err := tx.CreateBucketIfNotExists([]byte(replicationModePerfBucket))
		return err
	}); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("create replication_mode_perf bucket: %w", err)
	}
	return &Store{db: db}, nil
}

// Close closes the underlying BoltDB.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Save replaces the persisted stats snapshot atomically.
func (s *Store) Save(stats []ModeStats) error {
	if s == nil || s.db == nil || len(stats) == 0 {
		return nil
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(replicationModePerfBucket))
		if b == nil {
			return fmt.Errorf("replication_mode_perf bucket missing: %w", syscall.EIO)
		}
		for _, st := range stats {
			data, err := json.Marshal(st)
			if err != nil {
				return fmt.Errorf("encode mode stats: %w", syscall.EINVAL)
			}
			var key [8]byte
			binary.BigEndian.PutUint64(key[:], uint64(st.Mode))
			if err := b.Put(key[:], data); err != nil {
				return fmt.Errorf("persist mode stats: %w", syscall.EIO)
			}
		}
		return nil
	})
}

// Load reads all persisted mode stats. A missing bucket or empty store yields
// an empty slice.
func (s *Store) Load() ([]ModeStats, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	var out []ModeStats
	if err := s.db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(replicationModePerfBucket))
		if b == nil {
			return nil
		}
		return b.ForEach(func(_, v []byte) error {
			var st ModeStats
			if err := json.Unmarshal(v, &st); err != nil {
				return fmt.Errorf("decode mode stats: %w", syscall.EBADMSG)
			}
			out = append(out, st)
			return nil
		})
	}); err != nil {
		return nil, err
	}
	return out, nil
}
