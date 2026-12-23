package storage

import (
	"errors"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestPinPolicyValidation pins #1577: SetPinPolicy rejects invalid expiry and
// unsafe prefixes with EINVAL.
func TestPinPolicyValidation(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer func() { _ = s.Close() }()

	if err := s.SetPinPolicy([]string{"a/"}, -1); !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("negative expiry err = %v", err)
	}
	if err := s.SetPinPolicy([]string{"a/"}, 36501); !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("large expiry err = %v", err)
	}
	if err := s.SetPinPolicy([]string{"bad\\prefix"}, 0); !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("backslash prefix err = %v", err)
	}
}

// newPolicyStore builds a store with a pin policy configured.
func newPolicyStore(t *testing.T, prefixes []string, expiryDays int) *CASStore {
	t.Helper()
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if perr := s.SetPinPolicy(prefixes, expiryDays); perr != nil {
		t.Fatalf("set policy: %v", perr)
	}
	return s
}

// putBody writes a small object with a fixed content hash.
func putBody(t *testing.T, s *CASStore, name, hash string) {
	t.Helper()
	if err := s.Put(name, hash, 5, "", strings.NewReader("hello")); err != nil {
		t.Fatalf("put %s: %v", name, err)
	}
}

// TestPinPolicyAutoPinsMatchingWrites pins #1577: writes under a configured
// prefix are pinned after success and others are not.
func TestPinPolicyAutoPinsMatchingWrites(t *testing.T) {
	s := newPolicyStore(t, []string{"legal/"}, 30)
	putBody(t, s, "legal/contract", "hashlegal")
	putBody(t, s, "other/file", "hashother")

	if pinned, err := s.IsPinned("hashlegal"); err != nil || !pinned {
		t.Fatalf("legal/contract not pinned: pinned=%v err=%v", pinned, err)
	}
	if pinned, _ := s.IsPinned("hashother"); pinned {
		t.Fatal("other/file must not be auto-pinned")
	}

	rec, err := s.PinInfo("hashlegal")
	if err != nil {
		t.Fatalf("pin info: %v", err)
	}
	if rec.Identity != "policy:auto-pin" || rec.Reason != "auto-pin policy" {
		t.Fatalf("unexpected policy pin record: %+v", rec)
	}
	if rec.ExpiresAt <= time.Now().UnixNano() {
		t.Fatalf("policy pin must expire in the future, got %d", rec.ExpiresAt)
	}
}

// TestPinPolicyTimestampAndStats pins #1577: the timestamped write path applies
// the same policy and PinStats counts active pins.
func TestPinPolicyTimestampAndStats(t *testing.T) {
	s := newPolicyStore(t, []string{"legal/"}, 0)
	if _, err := s.PutWithTimestamp("legal/older", "hasholder", 5, "", strings.NewReader("hello"), time.Now().UnixNano()); err != nil {
		t.Fatalf("put timestamped: %v", err)
	}
	if pinned, _ := s.IsPinned("hasholder"); !pinned {
		t.Fatal("PutWithTimestamp legal write must be auto-pinned")
	}
	putBody(t, s, "legal/two", "hashtwo")

	if active, err := s.PinStats(); err != nil || active != 2 {
		t.Fatalf("PinStats = %d,%v, want 2", active, err)
	}
	if err := s.Unpin("hasholder", "policy:auto-pin"); err != nil {
		t.Fatalf("unpin: %v", err)
	}
	if active, _ := s.PinStats(); active != 1 {
		t.Fatalf("after unpin PinStats = %d, want 1", active)
	}
}

// TestPinPolicyUnsetNoAutoPin proves writes without a policy are not pinned.
func TestPinPolicyUnsetNoAutoPin(t *testing.T) {
	s, _ := NewCASStore(t.TempDir())
	defer func() { _ = s.Close() }()
	putBody(t, s, "legal/x", "hashx")
	if pinned, _ := s.IsPinned("hashx"); pinned {
		t.Fatal("no policy configured: write must not be pinned")
	}
}
