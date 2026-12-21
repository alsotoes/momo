package momofs

import (
	"fmt"
	"sync"
	"syscall"
	"time"
)

// LockMode is POSIX advisory lock mode (#1458).
type LockMode int

const (
	LockShared LockMode = iota
	LockExclusive
)

type lockEntry struct {
	owner   string
	mode    LockMode
	offset  int64
	length  int64
	expires time.Time
}

// LockManager implements bounded local POSIX advisory byte-range locks with
// lease expiry (#1458). Cross-node coordination remains follow-up.
type LockManager struct {
	mu    sync.Mutex
	locks map[string][]lockEntry
	now   func() time.Time
}

func NewLockManager() *LockManager {
	return &LockManager{locks: make(map[string][]lockEntry), now: time.Now}
}

func validateRange(offset, length int64) error {
	if offset < 0 || length < 0 {
		return fmt.Errorf("invalid lock range offset=%d length=%d: %w", offset, length, syscall.EINVAL)
	}
	return nil
}

func overlaps(aOff, aLen, bOff, bLen int64) bool {
	aEnd := aOff + aLen
	bEnd := bOff + bLen
	if aLen == 0 {
		aEnd = int64(^uint64(0) >> 1)
	}
	if bLen == 0 {
		bEnd = int64(^uint64(0) >> 1)
	}
	return aOff < bEnd && bOff < aEnd
}

// Acquire acquires or merges a byte-range lock for path; conflicts return EAGAIN.
func (lm *LockManager) Acquire(path, owner string, mode LockMode, offset, length int64, lease time.Duration) error {
	if path == "" || owner == "" || lease <= 0 {
		return fmt.Errorf("invalid lock args: %w", syscall.EINVAL)
	}
	if err := validateRange(offset, length); err != nil {
		return err
	}
	lm.mu.Lock()
	defer lm.mu.Unlock()
	now := lm.now()
	kept := lm.locks[path][:0]
	for _, e := range lm.locks[path] {
		if now.After(e.expires) {
			continue
		}
		conflict := e.owner != owner && (mode == LockExclusive || e.mode == LockExclusive) && overlaps(offset, length, e.offset, e.length)
		if conflict {
			return fmt.Errorf("lock conflict on %s: %w", path, syscall.EAGAIN)
		}
		kept = append(kept, e)
	}
	kept = append(kept, lockEntry{owner: owner, mode: mode, offset: offset, length: length, expires: now.Add(lease)})
	lm.locks[path] = kept
	return nil
}

// Unlock releases a matching owner lock; missing returns ENOENT.
func (lm *LockManager) Unlock(path, owner string, offset, length int64) error {
	if err := validateRange(offset, length); err != nil {
		return err
	}
	lm.mu.Lock()
	defer lm.mu.Unlock()
	list, ok := lm.locks[path]
	if !ok {
		return fmt.Errorf("lock not found: %w", syscall.ENOENT)
	}
	out := list[:0]
	removed := false
	for _, e := range list {
		if e.owner == owner && e.offset == offset && e.length == length {
			removed = true
			continue
		}
		out = append(out, e)
	}
	if !removed {
		return fmt.Errorf("lock not found: %w", syscall.ENOENT)
	}
	if len(out) == 0 {
		delete(lm.locks, path)
	} else {
		lm.locks[path] = out
	}
	return nil
}

// Renew extends lease for an existing owner lock; ENOENT if not held.
func (lm *LockManager) Renew(path, owner string, lease time.Duration) error {
	if lease <= 0 {
		return fmt.Errorf("invalid lease: %w", syscall.EINVAL)
	}
	lm.mu.Lock()
	defer lm.mu.Unlock()
	now := lm.now()
	found := false
	for i := range lm.locks[path] {
		if lm.locks[path][i].owner == owner && now.Before(lm.locks[path][i].expires) {
			lm.locks[path][i].expires = now.Add(lease)
			found = true
		}
	}
	if !found {
		return fmt.Errorf("lock not found: %w", syscall.ENOENT)
	}
	return nil
}

// ActiveLocks returns non-expired lock count for path (telemetry/tests).
func (lm *LockManager) ActiveLocks(path string) int {
	lm.mu.Lock()
	defer lm.mu.Unlock()
	now := lm.now()
	n := 0
	for _, e := range lm.locks[path] {
		if now.Before(e.expires) {
			n++
		}
	}
	return n
}
