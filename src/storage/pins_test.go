package storage

import (
	"bytes"
	"errors"
	"syscall"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
)

func pinTestStore(t *testing.T) (*CASStore, string, []byte) {
	t.Helper()
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	payload := []byte("pinned-payload")
	h := common.HashBytes(payload)
	if err := s.Put("obj", h, int64(len(payload)), "", bytes.NewReader(payload)); err != nil {
		t.Fatalf("put: %v", err)
	}
	return s, h, payload
}

func TestPinValidation(t *testing.T) {
	s, h, _ := pinTestStore(t)
	cases := []error{
		s.Pin("", "op", "why", time.Time{}),
		s.Pin(h, "", "why", time.Time{}),
		s.Pin(h, "op", "why", time.Now().Add(-time.Second)),
		s.Unpin("", "op"),
	}
	for i, err := range cases {
		if err == nil || !errors.Is(err, syscall.EINVAL) {
			t.Fatalf("case %d err=%v want EINVAL", i, err)
		}
	}
	if _, err := s.PinInfo(h); !errors.Is(err, syscall.ENOENT) {
		t.Fatalf("unpinned info err=%v", err)
	}
}

func TestPinInfo(t *testing.T) {
	s, h, _ := pinTestStore(t)
	exp := time.Now().Add(time.Hour)
	if err := s.Pin(h, "operator", "critical-system-blob", exp); err != nil {
		t.Fatalf("pin: %v", err)
	}
	rec, err := s.PinInfo(h)
	if err != nil || rec.Identity != "operator" || rec.Reason != "critical-system-blob" || rec.ExpiresAt == 0 {
		t.Fatalf("pin info: %+v err=%v", rec, err)
	}
	pinned, err := s.IsPinned(h)
	if err != nil || !pinned {
		t.Fatalf("IsPinned=%v err=%v", pinned, err)
	}
}

func TestPinSurvivesDeleteAndGCUntilUnpin(t *testing.T) {
	s, h, _ := pinTestStore(t)
	if err := s.Pin(h, "operator", "retain", time.Time{}); err != nil {
		t.Fatalf("pin: %v", err)
	}
	// Deleting the only name drops refcount to zero; pin must retain bytes.
	if err := s.Delete("obj"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if ok, _ := s.BlobExists(h); !ok {
		t.Fatal("pinned blob deleted immediately")
	}
	if err := s.sweepOrphanedBlobs(); err != nil {
		t.Fatalf("gc: %v", err)
	}
	if ok, _ := s.BlobExists(h); !ok {
		t.Fatal("pinned blob collected by GC")
	}
	// Unpin releases protection; next GC collects the orphan.
	if err := s.Unpin(h, "operator"); err != nil {
		t.Fatalf("unpin: %v", err)
	}
	if err := s.sweepOrphanedBlobs(); err != nil {
		t.Fatalf("gc2: %v", err)
	}
	if ok, _ := s.BlobExists(h); ok {
		t.Fatal("unpinned orphan must be collected")
	}
}

func TestPinExpiryReleasesAndAudits(t *testing.T) {
	s, h, _ := pinTestStore(t)
	if err := s.Pin(h, "operator", "short", time.Now().Add(20*time.Millisecond)); err != nil {
		t.Fatalf("pin: %v", err)
	}
	if err := s.Delete("obj"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	if pinned, err := s.IsPinned(h); err != nil || pinned {
		t.Fatalf("expired pin should not protect: pinned=%v err=%v", pinned, err)
	}
	// Re-pin and let the GC sweep expire it and collect the orphan.
	if err := s.Pin(h, "operator", "short2", time.Now().Add(10*time.Millisecond)); err != nil {
		t.Fatalf("pin2: %v", err)
	}
	time.Sleep(25 * time.Millisecond)
	if err := s.sweepOrphanedBlobs(); err != nil {
		t.Fatalf("gc: %v", err)
	}
	if ok, _ := s.BlobExists(h); ok {
		t.Fatal("expired pin orphan must be collected")
	}
}
