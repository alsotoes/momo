package momofs

import (
	"errors"
	"syscall"
	"testing"
	"time"
)

func TestLockManagerSharedExclusiveAndRange(t *testing.T) {
	lm := NewLockManager()
	fake := time.Unix(1000, 0)
	lm.now = func() time.Time { return fake }
	if err := lm.Acquire("/f", "a", LockShared, 0, 10, time.Second); err != nil {
		t.Fatalf("shared a: %v", err)
	}
	if err := lm.Acquire("/f", "b", LockShared, 5, 10, time.Second); err != nil {
		t.Fatalf("compatible shared b: %v", err)
	}
	if err := lm.Acquire("/f", "c", LockExclusive, 0, 10, time.Second); err == nil || !errors.Is(err, syscall.EAGAIN) {
		t.Fatalf("exclusive conflict err=%v", err)
	}
	if err := lm.Acquire("/f", "c", LockExclusive, 20, 5, time.Second); err != nil {
		t.Fatalf("non-overlap exclusive: %v", err)
	}
	if err := lm.Renew("/f", "a", 2*time.Second); err != nil {
		t.Fatalf("renew: %v", err)
	}
	if lm.ActiveLocks("/f") != 3 {
		t.Fatalf("active=%d", lm.ActiveLocks("/f"))
	}
	// Expiry frees the lock.
	fake = fake.Add(3 * time.Second)
	if lm.ActiveLocks("/f") != 0 {
		t.Fatalf("expired active=%d", lm.ActiveLocks("/f"))
	}
	if err := lm.Acquire("/f", "c", LockExclusive, 0, 10, time.Second); err != nil {
		t.Fatalf("after expiry: %v", err)
	}
	if err := lm.Unlock("/f", "c", 0, 10); err != nil {
		t.Fatalf("unlock: %v", err)
	}
	if err := lm.Unlock("/f", "c", 0, 10); err == nil || !errors.Is(err, syscall.ENOENT) {
		t.Fatalf("unlock missing err=%v", err)
	}
}

func TestLockManagerValidationAndSameOwner(t *testing.T) {
	lm := NewLockManager()
	if err := lm.Acquire("", "a", LockShared, 0, 1, time.Second); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("empty path err=%v", err)
	}
	if err := lm.Acquire("/f", "a", LockShared, -1, 1, time.Second); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("negative offset err=%v", err)
	}
	if err := lm.Acquire("/f", "a", LockExclusive, 0, 5, time.Second); err != nil {
		t.Fatalf("a exclusive: %v", err)
	}
	if err := lm.Acquire("/f", "a", LockExclusive, 2, 5, time.Second); err != nil {
		t.Fatalf("same owner merge: %v", err)
	}
	if err := lm.Renew("/f", "missing", time.Second); err == nil || !errors.Is(err, syscall.ENOENT) {
		t.Fatalf("renew missing err=%v", err)
	}
	if err := lm.Renew("/f", "a", 0); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("renew bad lease err=%v", err)
	}
}
