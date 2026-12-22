package storage

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/alsotoes/momo/src/common"
	bolt "go.etcd.io/bbolt"
)

var bucketSnapshots = []byte("bucket_snapshots")
var bucketSnapshotItems = []byte("bucket_snapshot_items")

const maxSnapshotObjects = 10000

// BucketSnapshot is immutable per-bucket metadata PITR record (#1441).
type BucketSnapshot struct {
	ID        string `json:"id"`
	Bucket    string `json:"bucket"`
	CreatedAt int64  `json:"created_at"`
	Objects   int    `json:"objects"`
}

type snapshotItem struct {
	Name       string `json:"name"`
	Hash       string `json:"hash"`
	Size       int64  `json:"size"`
	RemotePath string `json:"remote_path"`
	ModTime    int64  `json:"mod_time"`
}

func ensureSnapshotBuckets(tx *bolt.Tx) error {
	if _, err := tx.CreateBucketIfNotExists(bucketSnapshots); err != nil {
		return err
	}
	_, err := tx.CreateBucketIfNotExists(bucketSnapshotItems)
	return err
}

// CreateBucketSnapshot captures metadata for objects under bucket/ (#1441).
func (s *CASStore) CreateBucketSnapshot(bucket string) (snap BucketSnapshot, err error) {
	defer common.RecoverErr("CASStore.CreateBucketSnapshot", &err)
	if bucket == "" || strings.ContainsAny(bucket, "/\\") {
		return BucketSnapshot{}, fmt.Errorf("invalid snapshot bucket: %w", syscall.EINVAL)
	}
	prefix := bucket + "/"
	now := time.Now().UTC().UnixNano()
	snap = BucketSnapshot{ID: strconv.FormatInt(now, 36), Bucket: bucket, CreatedAt: now}
	s.mu.Lock()
	defer s.mu.Unlock()
	err = s.db.Update(func(tx *bolt.Tx) error {
		if err := ensureSnapshotBuckets(tx); err != nil {
			return err
		}
		count, err := captureSnapshotTx(tx, snap.ID, prefix)
		if err != nil {
			return err
		}
		snap.Objects = count
		return putSnapshotHeaderTx(tx, snap)
	})
	return snap, err
}

func captureSnapshotTx(tx *bolt.Tx, id, prefix string) (int, error) {
	ns := tx.Bucket(bucketNamespace)
	if ns == nil {
		return 0, nil
	}
	count := 0
	c := ns.Cursor()
	for k, v := c.First(); k != nil; k, v = c.Next() {
		if !strings.HasPrefix(string(k), prefix) {
			continue
		}
		if count >= maxSnapshotObjects {
			return 0, fmt.Errorf("bucket snapshot exceeds %d objects: %w", maxSnapshotObjects, syscall.EFBIG)
		}
		if err := snapshotOneTx(tx, id, string(k), string(v)); err != nil {
			return 0, err
		}
		count++
	}
	return count, nil
}

func snapshotOneTx(tx *bolt.Tx, id, name, hash string) error {
	item, err := snapshotItemTx(tx, name, hash)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(item)
	if err != nil {
		return err
	}
	return tx.Bucket(bucketSnapshotItems).Put([]byte(id+"\x00"+name), raw)
}

func putSnapshotHeaderTx(tx *bolt.Tx, snap BucketSnapshot) error {
	raw, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	return tx.Bucket(bucketSnapshots).Put([]byte(snap.ID), raw)
}

func snapshotItemTx(tx *bolt.Tx, name, hash string) (snapshotItem, error) {
	item := snapshotItem{Name: name, Hash: hash}
	if obj := tx.Bucket(bucketObjects); obj != nil {
		if sb := obj.Get([]byte(hash)); len(sb) > 0 {
			meta, err := decodeObjectMeta(sb)
			if err != nil {
				return item, err
			}
			item.Size = meta.Size
		}
	}
	if mt := tx.Bucket(bucketModTimes); mt != nil {
		if mb := mt.Get([]byte(name)); len(mb) >= 8 {
			item.ModTime = int64(binary.BigEndian.Uint64(mb[:8]))
		}
	}
	if paths := tx.Bucket(bucketPaths); paths != nil {
		if pb := paths.Get([]byte(name)); pb != nil {
			item.RemotePath = string(pb)
		}
	}
	return item, nil
}

// ListBucketSnapshots returns snapshots for one bucket in creation order.
func (s *CASStore) ListBucketSnapshots(bucket string) (out []BucketSnapshot, err error) {
	defer common.RecoverErr("CASStore.ListBucketSnapshots", &err)
	s.mu.RLock()
	defer s.mu.RUnlock()
	err = s.db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketSnapshots)
		if b == nil {
			return nil
		}
		return b.ForEach(func(_, v []byte) error {
			var snap BucketSnapshot
			if jerr := json.Unmarshal(v, &snap); jerr != nil {
				return jerr
			}
			if bucket == "" || snap.Bucket == bucket {
				out = append(out, snap)
			}
			return nil
		})
	})
	return out, err
}

// RestoreBucketSnapshot reconciles bucket/ namespace metadata to the snapshot
// (deletes newer names, restores snapshot records); blobs are immutable.
func (s *CASStore) RestoreBucketSnapshot(id string) (restored int, err error) {
	defer common.RecoverErr("CASStore.RestoreBucketSnapshot", &err)
	if id == "" {
		return 0, fmt.Errorf("snapshot id required: %w", syscall.EINVAL)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	err = s.db.Update(func(tx *bolt.Tx) error {
		hb := tx.Bucket(bucketSnapshots)
		if hb == nil || hb.Get([]byte(id)) == nil {
			return fmt.Errorf("snapshot %q not found: %w", id, syscall.ENOENT)
		}
		var snap BucketSnapshot
		if jerr := json.Unmarshal(hb.Get([]byte(id)), &snap); jerr != nil {
			return jerr
		}
		n, rerr := restoreSnapshotTx(tx, id, snap.Bucket)
		restored = n
		return rerr
	})
	return restored, err
}

func restoreItemTx(tx *bolt.Tx, name string, item snapshotItem) error {
	meta := ObjectMeta{Size: item.Size, RefCount: 1}
	if err := putObjectMeta(tx, item.Hash, meta); err != nil {
		return err
	}
	if err := putModTime(tx, name, item.ModTime); err != nil {
		return err
	}
	if err := putRemotePath(tx, name, item.RemotePath); err != nil {
		return err
	}
	return tx.Bucket(bucketTombstones).Delete([]byte(name))
}

func restoreSnapshotTx(tx *bolt.Tx, id, bucket string) (int, error) {
	items := tx.Bucket(bucketSnapshotItems)
	if items == nil {
		return 0, fmt.Errorf("snapshot items bucket missing: %w", syscall.EIO)
	}
	keep, err := loadSnapshotItems(items, id)
	if err != nil {
		return 0, err
	}
	ns := tx.Bucket(bucketNamespace)
	prefix := bucket + "/"
	if bucket == "" {
		prefix = ""
	}
	if err := deleteStaleNames(tx, ns, prefix, keep); err != nil {
		return 0, err
	}
	restored := 0
	for name, item := range keep {
		if perr := ns.Put([]byte(name), []byte(item.Hash)); perr != nil {
			return 0, perr
		}
		if rerr := restoreItemTx(tx, name, item); rerr != nil {
			return 0, rerr
		}
		restored++
	}
	return restored, nil
}

func loadSnapshotItems(items *bolt.Bucket, id string) (map[string]snapshotItem, error) {
	keep := make(map[string]snapshotItem)
	prefix := []byte(id + "\x00")
	it := items.Cursor()
	for k, v := it.Seek(prefix); k != nil && strings.HasPrefix(string(k), string(prefix)); k, v = it.Next() {
		var item snapshotItem
		if jerr := json.Unmarshal(v, &item); jerr != nil {
			return nil, jerr
		}
		keep[item.Name] = item
	}
	return keep, nil
}

func deleteStaleNames(tx *bolt.Tx, ns *bolt.Bucket, prefix string, keep map[string]snapshotItem) error {
	var stale [][]byte
	cur := ns.Cursor()
	for k, _ := cur.Seek([]byte(prefix)); k != nil && strings.HasPrefix(string(k), prefix); k, _ = cur.Next() {
		if _, ok := keep[string(k)]; !ok {
			stale = append(stale, append([]byte(nil), k...))
		}
	}
	for _, k := range stale {
		if derr := ns.Delete(k); derr != nil {
			return derr
		}
		_ = tx.Bucket(bucketModTimes).Delete(k)
	}
	return nil
}

// DeleteBucketSnapshot removes snapshot metadata (objects untouched).
func (s *CASStore) DeleteBucketSnapshot(id string) (err error) {
	defer common.RecoverErr("CASStore.DeleteBucketSnapshot", &err)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.Update(func(tx *bolt.Tx) error {
		hb := tx.Bucket(bucketSnapshots)
		if hb == nil || hb.Get([]byte(id)) == nil {
			return fmt.Errorf("snapshot %q not found: %w", id, syscall.ENOENT)
		}
		if err := hb.Delete([]byte(id)); err != nil {
			return err
		}
		items := tx.Bucket(bucketSnapshotItems)
		if items == nil {
			return nil
		}
		prefix := id + "\x00"
		var keys [][]byte
		c := items.Cursor()
		for k, _ := c.Seek([]byte(prefix)); k != nil && strings.HasPrefix(string(k), prefix); k, _ = c.Next() {
			keys = append(keys, append([]byte(nil), k...))
		}
		for _, k := range keys {
			if err := items.Delete(k); err != nil {
				return err
			}
		}
		return nil
	})
}

// CreateMetadataSnapshot captures all namespace objects metadata (#1457).
func (s *CASStore) CreateMetadataSnapshot() (snap BucketSnapshot, err error) {
	defer common.RecoverErr("CASStore.CreateMetadataSnapshot", &err)
	now := time.Now().UTC().UnixNano()
	snap = BucketSnapshot{ID: "all-" + strconv.FormatInt(now, 36), Bucket: "", CreatedAt: now}
	s.mu.Lock()
	defer s.mu.Unlock()
	err = s.db.Update(func(tx *bolt.Tx) error {
		if eerr := ensureSnapshotBuckets(tx); eerr != nil {
			return eerr
		}
		count, cerr := captureSnapshotTx(tx, snap.ID, "")
		if cerr != nil {
			return cerr
		}
		snap.Objects = count
		return putSnapshotHeaderTx(tx, snap)
	})
	return snap, err
}

// ListMetadataSnapshots lists whole-store snapshots in header-key order.
func (s *CASStore) ListMetadataSnapshots() (out []BucketSnapshot, err error) {
	defer common.RecoverErr("CASStore.ListMetadataSnapshots", &err)
	s.mu.RLock()
	defer s.mu.RUnlock()
	err = s.db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketSnapshots)
		if b == nil {
			return nil
		}
		return b.ForEach(func(_, v []byte) error {
			var snap BucketSnapshot
			if jerr := json.Unmarshal(v, &snap); jerr != nil {
				return jerr
			}
			if snap.Bucket == "" {
				out = append(out, snap)
			}
			return nil
		})
	})
	return out, err
}

// VerifyMetadataSnapshot verifies header, item count and non-empty hashes (#1457).
func (s *CASStore) VerifyMetadataSnapshot(id string) (err error) {
	defer common.RecoverErr("CASStore.VerifyMetadataSnapshot", &err)
	if id == "" {
		return fmt.Errorf("snapshot id required: %w", syscall.EINVAL)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.db.View(func(tx *bolt.Tx) error {
		return verifyMetadataSnapshotTx(tx, id)
	})
}

func verifyMetadataSnapshotTx(tx *bolt.Tx, id string) error {
	hb := tx.Bucket(bucketSnapshots)
	if hb == nil || hb.Get([]byte(id)) == nil {
		return fmt.Errorf("snapshot %q not found: %w", id, syscall.ENOENT)
	}
	var snap BucketSnapshot
	if jerr := json.Unmarshal(hb.Get([]byte(id)), &snap); jerr != nil {
		return jerr
	}
	items := tx.Bucket(bucketSnapshotItems)
	if items == nil {
		return fmt.Errorf("snapshot items bucket missing: %w", syscall.EIO)
	}
	keep, lerr := loadSnapshotItems(items, id)
	if lerr != nil {
		return lerr
	}
	if len(keep) != snap.Objects {
		return fmt.Errorf("snapshot item count %d != header %d: %w", len(keep), snap.Objects, syscall.EIO)
	}
	for name, item := range keep {
		if name == "" || item.Hash == "" {
			return fmt.Errorf("snapshot item corrupt: %w", syscall.EIO)
		}
	}
	return nil
}

// RestoreMetadataSnapshot restores all namespace metadata to snapshot id (#1457).
func (s *CASStore) RestoreMetadataSnapshot(id string) (restored int, err error) {
	defer common.RecoverErr("CASStore.RestoreMetadataSnapshot", &err)
	if err = s.VerifyMetadataSnapshot(id); err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	err = s.db.Update(func(tx *bolt.Tx) error {
		n, rerr := restoreSnapshotTx(tx, id, "")
		restored = n
		return rerr
	})
	return restored, err
}

// DeleteMetadataSnapshot removes snapshot metadata (#1457).
func (s *CASStore) DeleteMetadataSnapshot(id string) (err error) {
	defer common.RecoverErr("CASStore.DeleteMetadataSnapshot", &err)
	return s.DeleteBucketSnapshot(id)
}

// StartMetadataSnapshots schedules metadata snapshots with retention (#1457).
func (s *CASStore) StartMetadataSnapshots(interval time.Duration, keep int) {
	if interval <= 0 || keep < 1 {
		return
	}
	s.snapshotOnce.Do(func() {
		s.snapshotDone = make(chan struct{})
		s.snapshotWG.Add(1)
		go func() {
			defer s.snapshotWG.Done()
			_ = s.runMetadataSnapshotScheduler(interval, keep)
		}()
	})
}

// runMetadataSnapshotScheduler is the snapshot ticker loop. It carries the
// goroutine panic boundary (Rule 37) so a panic cannot crash the process.
func (s *CASStore) runMetadataSnapshotScheduler(interval time.Duration, keep int) (err error) {
	defer common.RecoverErr("CASStore.metadataSnapshotScheduler", &err)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-s.snapshotDone:
			return nil
		case <-t.C:
			s.snapshotTick(keep)
		}
	}
}

func (s *CASStore) snapshotTick(keep int) {
	if _, err := s.CreateMetadataSnapshot(); err != nil {
		return
	}
	list, err := s.ListMetadataSnapshots()
	if err != nil || len(list) <= keep {
		return
	}
	for _, snap := range list[:len(list)-keep] {
		if strings.HasPrefix(snap.ID, "all-") {
			_ = s.DeleteMetadataSnapshot(snap.ID)
		}
	}
}
