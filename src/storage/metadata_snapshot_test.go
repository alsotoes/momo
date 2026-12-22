package storage

import (
	"bytes"
	"errors"
	"syscall"
	"testing"
	"time"

	"go.uber.org/goleak"
)

func TestMetadataSnapshotCreateVerifyRestore(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer func() { _ = s.Close() }()
	if err := s.Put("a", "h1", 1, "", bytes.NewReader([]byte("a"))); err != nil {
		t.Fatalf("put: %v", err)
	}
	snap, err := s.CreateMetadataSnapshot()
	if err != nil || snap.Objects != 1 || snap.Bucket != "" {
		t.Fatalf("snap=%+v err=%v", snap, err)
	}
	if err := s.VerifyMetadataSnapshot(snap.ID); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := s.Put("b", "h2", 1, "", bytes.NewReader([]byte("b"))); err != nil {
		t.Fatalf("put b: %v", err)
	}
	restored, err := s.RestoreMetadataSnapshot(snap.ID)
	if err != nil || restored != 1 {
		t.Fatalf("restore=%d err=%v", restored, err)
	}
	if _, err := s.GetMeta("b"); err == nil {
		t.Fatal("b should be removed by restore")
	}
	if err := s.DeleteMetadataSnapshot(snap.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := s.VerifyMetadataSnapshot(snap.ID); err == nil || !errors.Is(err, syscall.ENOENT) {
		t.Fatalf("missing verify err=%v", err)
	}
	if _, err := s.ListMetadataSnapshots(); err != nil {
		t.Fatalf("list: %v", err)
	}
}

func TestMetadataSnapshotValidation(t *testing.T) {
	s, _ := NewCASStore(t.TempDir())
	defer func() { _ = s.Close() }()
	if err := s.VerifyMetadataSnapshot(""); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("empty verify err=%v", err)
	}
}

func TestMetadataSnapshotSchedulerRetention(t *testing.T) {
	defer goleak.VerifyNone(t)
	s, _ := NewCASStore(t.TempDir())
	defer func() { _ = s.Close() }()
	for i := 0; i < 4; i++ {
		if _, err := s.CreateMetadataSnapshot(); err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}
	s.snapshotTick(2)
	list, _ := s.ListMetadataSnapshots()
	if len(list) != 2 {
		t.Fatalf("retention snapshots=%d", len(list))
	}
	// Scheduler start/stop lifecycle without relying on timing.
	s.StartMetadataSnapshots(5*time.Millisecond, 2)
}
