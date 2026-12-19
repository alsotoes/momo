package storage

import (
	"encoding/binary"
	"fmt"
	"strings"
	"syscall"

	"github.com/alsotoes/momo/src/common"
	bolt "go.etcd.io/bbolt"
)

type MetadataFilter struct {
	Prefix   string
	Suffix   string
	Hash     string
	MinSize  int64
	MaxSize  int64
	FromTime int64
	ToTime   int64
	Limit    int
}

func (f MetadataFilter) validate() error {
	if f.MinSize < 0 || f.MaxSize < 0 || (f.MaxSize > 0 && f.MinSize > f.MaxSize) {
		return fmt.Errorf("invalid metadata size range: %w", syscall.EINVAL)
	}
	if f.FromTime < 0 || f.ToTime < 0 || (f.ToTime > 0 && f.FromTime > f.ToTime) {
		return fmt.Errorf("invalid metadata time range: %w", syscall.EINVAL)
	}
	return nil
}

func (f MetadataFilter) normalizedLimit() int {
	if f.Limit <= 0 {
		return 100
	}
	if f.Limit > 1000 {
		return 1000
	}
	return f.Limit
}

func (f MetadataFilter) matchesName(name, hash string) bool {
	if !strings.HasPrefix(name, f.Prefix) || !strings.HasSuffix(name, f.Suffix) {
		return false
	}
	return f.Hash == "" || hash == f.Hash
}

func (f MetadataFilter) matchesMeta(meta *common.FileMetadata) bool {
	if f.MinSize > 0 && meta.Size < f.MinSize {
		return false
	}
	if f.MaxSize > 0 && meta.Size > f.MaxSize {
		return false
	}
	if f.FromTime > 0 && meta.ModTime < f.FromTime {
		return false
	}
	return f.ToTime == 0 || meta.ModTime <= f.ToTime
}

func decodeSearchEntry(tx *bolt.Tx, name string, k, v []byte) (common.FileMetadata, error) {
	meta := common.FileMetadata{Name: name, Hash: string(v)}
	if obj := tx.Bucket(bucketObjects); obj != nil {
		if sb := obj.Get(v); len(sb) > 0 {
			decoded, err := decodeObjectMeta(sb)
			if err != nil {
				return meta, err
			}
			meta.Size = decoded.Size
		}
	}
	if mtimes := tx.Bucket(bucketModTimes); mtimes != nil {
		if mb := mtimes.Get(k); len(mb) >= 8 {
			meta.ModTime = int64(binary.BigEndian.Uint64(mb[:8]))
		}
	}
	if paths := tx.Bucket(bucketPaths); paths != nil {
		if pb := paths.Get(k); pb != nil {
			meta.RemotePath = string(pb)
		}
	}
	return meta, nil
}

// SearchMetadata returns deterministic sorted metadata matching filter using
// the namespace bucket (bounded scan; no new on-disk index).
func (s *CASStore) SearchMetadata(f MetadataFilter) (list []common.FileMetadata, err error) {
	defer common.RecoverErr("CASStore.SearchMetadata", &err)
	if err = f.validate(); err != nil {
		return nil, err
	}
	limit := f.normalizedLimit()
	s.mu.RLock()
	defer s.mu.RUnlock()
	err = s.db.View(func(tx *bolt.Tx) error {
		list, err = searchMetadataTx(tx, f, limit)
		return err
	})
	return list, err
}

func searchMetadataTx(tx *bolt.Tx, f MetadataFilter, limit int) ([]common.FileMetadata, error) {
	ns := tx.Bucket(bucketNamespace)
	if ns == nil {
		return nil, nil
	}
	var list []common.FileMetadata
	tomb := tx.Bucket(bucketTombstones)
	c := ns.Cursor()
	for k, v := c.First(); k != nil && len(list) < limit; k, v = c.Next() {
		if tomb != nil && tomb.Get(k) != nil {
			continue
		}
		if !f.matchesName(string(k), string(v)) {
			continue
		}
		meta, derr := decodeSearchEntry(tx, string(k), k, v)
		if derr != nil {
			return nil, derr
		}
		if f.matchesMeta(&meta) {
			list = append(list, meta)
		}
	}
	return list, nil
}
