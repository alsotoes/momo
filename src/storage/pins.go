package storage

import (
	"encoding/json"
	"fmt"
	"log"
	"syscall"
	"time"

	"github.com/alsotoes/momo/src/common"
	"go.etcd.io/bbolt"
)

// PinRecord is bounded GC pin metadata (#1464). Pin protects blobs/objects
// from refcount-zero GC; it is distinct from R10 Object Lock WORM/legal hold
// (which remains authoritative for protected versions).
type PinRecord struct {
	Hash      string `json:"hash"`
	Identity  string `json:"identity"`
	Reason    string `json:"reason"`
	CreatedAt int64  `json:"created_at"`
	ExpiresAt int64  `json:"expires_at,omitempty"` // unix nano; 0 = no expiry
}

// Pin protects hash from GC/orphan deletion until unpin or expiry. Callers
// enforce authorization; identity/reason are recorded and audited. It never
// bypasses or weakens Object Lock retention/legal hold.
func (s *CASStore) Pin(hash, identity, reason string, expiresAt time.Time) (err error) {
	defer common.RecoverErr("CASStore.Pin", &err)
	if hash == "" || identity == "" {
		return fmt.Errorf("pin requires hash and identity: %w", syscall.EINVAL)
	}
	rec := PinRecord{Hash: hash, Identity: identity, Reason: reason, CreatedAt: time.Now().UnixNano()}
	if !expiresAt.IsZero() {
		if !expiresAt.After(time.Now()) {
			return fmt.Errorf("pin expiry must be in the future: %w", syscall.EINVAL)
		}
		rec.ExpiresAt = expiresAt.UnixNano()
	}
	data, jerr := json.Marshal(rec)
	if jerr != nil {
		return fmt.Errorf("encode pin: %w", syscall.EIO)
	}
	s.mu.Lock()
	err = s.db.Update(func(tx *bbolt.Tx) error {
		if b := tx.Bucket(bucketPins); b != nil {
			return b.Put([]byte(hash), data)
		}
		return fmt.Errorf("pins bucket not found: %w", syscall.EIO)
	})
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.auditPin("PinBlob", hash, identity, "success")
	return nil
}

// Unpin releases protection for hash and audits the action.
func (s *CASStore) Unpin(hash, identity string) (err error) {
	defer common.RecoverErr("CASStore.Unpin", &err)
	if hash == "" || identity == "" {
		return fmt.Errorf("unpin requires hash and identity: %w", syscall.EINVAL)
	}
	s.mu.Lock()
	err = s.db.Update(func(tx *bbolt.Tx) error {
		if b := tx.Bucket(bucketPins); b != nil {
			return b.Delete([]byte(hash))
		}
		return nil
	})
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.auditPin("UnpinBlob", hash, identity, "success")
	return nil
}

// IsPinned reports whether hash has an active (non-expired) pin.
func (s *CASStore) IsPinned(hash string) (pinned bool, err error) {
	defer common.RecoverErr("CASStore.IsPinned", &err)
	s.mu.RLock()
	defer s.mu.RUnlock()
	err = s.db.View(func(tx *bbolt.Tx) error {
		pinned = isPinnedTx(tx, hash, time.Now().UnixNano())
		return nil
	})
	return pinned, err
}

// PinInfo returns the active pin record for hash, or ENOENT.
func (s *CASStore) PinInfo(hash string) (PinRecord, error) {
	var rec PinRecord
	s.mu.RLock()
	defer s.mu.RUnlock()
	err := s.db.View(func(tx *bbolt.Tx) error {
		b := tx.Bucket(bucketPins)
		if b == nil {
			return syscall.ENOENT
		}
		v := b.Get([]byte(hash))
		if v == nil {
			return syscall.ENOENT
		}
		if jerr := json.Unmarshal(v, &rec); jerr != nil {
			return fmt.Errorf("decode pin: %w", syscall.EIO)
		}
		if rec.ExpiresAt > 0 && rec.ExpiresAt <= time.Now().UnixNano() {
			return syscall.ENOENT
		}
		return nil
	})
	return rec, err
}

// isPinnedTx reports active pin status inside a transaction; expired pins are
// removed lazily and reported as not pinned.
func isPinnedTx(tx *bbolt.Tx, hash string, now int64) bool {
	b := tx.Bucket(bucketPins)
	if b == nil {
		return false
	}
	v := b.Get([]byte(hash))
	if v == nil {
		return false
	}
	var rec PinRecord
	if jerr := json.Unmarshal(v, &rec); jerr != nil {
		// Fail closed: unreadable pin metadata protects data.
		return true
	}
	if rec.ExpiresAt > 0 && rec.ExpiresAt <= now {
		_ = b.Delete([]byte(hash))
		return false
	}
	return true
}

// expirePinsTx removes expired pins and returns their hashes for audit.
func expirePinsTx(tx *bbolt.Tx, now int64) []string {
	b := tx.Bucket(bucketPins)
	if b == nil {
		return nil
	}
	var expired []string
	c := b.Cursor()
	for k, v := c.First(); k != nil; k, v = c.Next() {
		var rec PinRecord
		if jerr := json.Unmarshal(v, &rec); jerr != nil {
			continue
		}
		if rec.ExpiresAt > 0 && rec.ExpiresAt <= now {
			expired = append(expired, string(k))
		}
	}
	for _, h := range expired {
		_ = b.Delete([]byte(h))
	}
	return expired
}

func (s *CASStore) auditPin(op, hash, identity, outcome string) {
	entry := &common.AuditLogEntry{
		Identity: identity, Operation: op, Resource: hash,
		Outcome: outcome, RequestID: "pin",
	}
	if err := s.WriteAuditLog(entry); err != nil {
		log.Printf("AUDIT: failed to write pin audit %s %s: %v", op, hash, err)
	}
}
