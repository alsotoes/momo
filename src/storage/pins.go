package storage

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"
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

// SetPinPolicy configures auto-pinning of writes whose name starts with one of
// prefixes (#1577). An empty prefix list disables the policy; a prefix that
// contains a backslash or NUL is invalid. expiryDays bounds the policy pin
// lifetime (0 = no expiry, 0..36500). Invalid input fails with EINVAL.
func (s *CASStore) SetPinPolicy(prefixes []string, expiryDays int) error {
	if expiryDays < 0 || expiryDays > 36500 {
		return fmt.Errorf("auto_pin_expiry_days must be between 0 and 36500: %w", syscall.EINVAL)
	}
	clean := make([]string, 0, len(prefixes))
	for _, p := range prefixes {
		if strings.ContainsAny(p, "\\\x00") {
			return fmt.Errorf("invalid auto-pin prefix %q: %w", p, syscall.EINVAL)
		}
		clean = append(clean, p)
	}
	s.pinPolicyMu.Lock()
	s.pinPolicyPrefixes = clean
	s.pinPolicyExpiry = time.Duration(expiryDays) * 24 * time.Hour
	s.pinPolicyMu.Unlock()
	return nil
}

// maybeAutoPin applies the [pins] auto-pin policy after a successful write
// (#1577). A pin failure never fails the write; it is audited and logged.
func (s *CASStore) maybeAutoPin(name, hash string) {
	s.pinPolicyMu.RLock()
	prefixes := s.pinPolicyPrefixes
	expiry := s.pinPolicyExpiry
	s.pinPolicyMu.RUnlock()
	if len(prefixes) == 0 || hash == "" {
		return
	}
	matched := false
	for _, p := range prefixes {
		if strings.HasPrefix(name, p) {
			matched = true
			break
		}
	}
	if !matched {
		return
	}
	var expiresAt time.Time
	if expiry > 0 {
		expiresAt = time.Now().Add(expiry)
	}
	if err := s.Pin(hash, "policy:auto-pin", "auto-pin policy", expiresAt); err != nil {
		log.Printf("AUDIT: auto-pin policy failed for %s: %v", common.SanitizeLog(name), err)
	}
}

// PinStats returns the number of active (unexpired) GC pins (#1577).
func (s *CASStore) PinStats() (active int, err error) {
	defer common.RecoverErr("CASStore.PinStats", &err)
	now := time.Now().UnixNano()
	s.mu.RLock()
	defer s.mu.RUnlock()
	err = s.db.View(func(tx *bbolt.Tx) error {
		b := tx.Bucket(bucketPins)
		if b == nil {
			return nil
		}
		return b.ForEach(func(_, v []byte) error {
			var rec PinRecord
			if jerr := json.Unmarshal(v, &rec); jerr != nil {
				return nil
			}
			if rec.ExpiresAt == 0 || rec.ExpiresAt > now {
				active++
			}
			return nil
		})
	})
	return active, err
}
