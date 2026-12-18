package storage

import (
	"encoding/binary"
	"testing"

	bolt "go.etcd.io/bbolt"
)

func legacyMeta(size, refCount uint64) []byte {
	b := make([]byte, 24)
	binary.BigEndian.PutUint64(b[0:8], size)
	binary.BigEndian.PutUint64(b[8:16], refCount)
	return b
}

func TestCollectOrphanedBlobs(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer func() { _ = s.Close() }()

	s.EnableAccessHeat()
	s.RecordAccess("orphan")

	err = s.db.Update(func(tx *bolt.Tx) error {
		obj := tx.Bucket(bucketObjects)
		if err := obj.Put([]byte("orphan"), legacyMeta(10, 0)); err != nil {
			return err
		}
		if err := obj.Put([]byte("alive"), legacyMeta(7, 1)); err != nil {
			return err
		}
		if err := obj.Put([]byte("short"), []byte("x")); err != nil {
			return err
		}
		hashes, bytes := collectOrphanedBlobs(tx)
		if len(hashes) != 1 || hashes[0] != "orphan" || bytes != 10 {
			t.Fatalf("collect = %v bytes=%d, want [orphan] 10", hashes, bytes)
		}
		if obj.Get([]byte("orphan")) != nil {
			t.Fatal("orphan metadata must be deleted")
		}
		if obj.Get([]byte("alive")) == nil || obj.Get([]byte("short")) == nil {
			t.Fatal("alive/short metadata must stay")
		}
		s.deleteOrphanedBlobs(hashes)
		if s.AccessHeat("orphan") != 0 {
			t.Fatal("orphan heat must be cleared")
		}
		if st := s.AccessHeatStats(); st.EvictionsHot != 1 {
			t.Fatalf("expected hot eviction, got %+v", st)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
}
