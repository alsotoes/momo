package storage

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"syscall"

	"github.com/alsotoes/momo/src/common"
	"go.etcd.io/bbolt"
)

var (
	bucketRawAlloc = []byte("raw_alloc")
	bucketRawFree  = []byte("raw_free") // free extents: 8-byte offset -> 8-byte length
)

// rawExtent is one reusable free device range (#1460).
type rawExtent struct {
	offset int64
	length int64
}

// RawBlobStore implements BlobStore using direct I/O on a raw block device.
// A crash-safe bump/free-extent allocator assigns each blob a contiguous
// region; deleted extents are persisted in bbolt and reused (coalescing
// adjacent extents). The allocation table (hash -> offset+length) and free
// list live in a local bbolt DB.
type RawBlobStore struct {
	device        *os.File
	allocDB       *bbolt.DB
	mu            sync.Mutex
	nextOffset    int64
	maxObjectSize int64
	tempDir       string
	free          []rawExtent
}

// NewRawBlobStore creates a new RawBlobStore. The device path is taken
// from cfg.RawDevicePath, falling back to daemon.Drive. The allocation
// table DB is stored in daemon.Data/raw_alloc.db.
func NewRawBlobStore(cfg common.ConfigurationStorage, daemon *common.Daemon) (rbs *RawBlobStore, err error) {
	defer common.RecoverErr("NewRawBlobStore", &err)

	devicePath, err := resolveRawDevicePath(cfg, daemon)
	if err != nil {
		return nil, err
	}
	if err := prepareRawPaths(daemon.Data, devicePath); err != nil {
		return nil, err
	}

	device, err := os.OpenFile(devicePath, os.O_RDWR|os.O_CREATE, 0644)
	if err != nil {
		return nil, fmt.Errorf("raw: failed to open device %s: %w", devicePath, syscall.EIO)
	}

	allocDB, err := bbolt.Open(filepath.Join(daemon.Data, "raw_alloc.db"), 0600, nil)
	if err != nil {
		device.Close()
		return nil, fmt.Errorf("raw: failed to open allocation DB: %w", syscall.EIO)
	}

	nextOffset, free, err := loadRawAllocState(allocDB)
	if err != nil {
		allocDB.Close()
		device.Close()
		return nil, fmt.Errorf("raw: failed to init allocation table: %w", err)
	}

	return &RawBlobStore{
		device:        device,
		allocDB:       allocDB,
		nextOffset:    nextOffset,
		maxObjectSize: common.ResolveObjectLimits(cfg.MaxObjectSize).MaxObject,
		tempDir:       daemon.Data,
		free:          free,
	}, nil
}

func resolveRawDevicePath(cfg common.ConfigurationStorage, daemon *common.Daemon) (string, error) {
	devicePath := cfg.RawDevicePath
	if devicePath == "" {
		devicePath = daemon.Drive
	}
	if devicePath == "" {
		return "", fmt.Errorf("raw device path is required (set raw_device_path or daemon.drive): %w", syscall.EINVAL)
	}
	return devicePath, nil
}

func prepareRawPaths(dataDir, devicePath string) error {
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return fmt.Errorf("raw: failed to create data dir: %w", syscall.EIO)
	}
	if dir := filepath.Dir(devicePath); dir != "." && dir != "/" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return fmt.Errorf("raw: failed to create device dir: %w", syscall.EIO)
		}
	}
	return nil
}

func loadRawAllocState(db *bbolt.DB) (nextOffset int64, free []rawExtent, err error) {
	err = db.Update(func(tx *bbolt.Tx) error {
		b, err := tx.CreateBucketIfNotExists(bucketRawAlloc)
		if err != nil {
			return err
		}
		if _, err := tx.CreateBucketIfNotExists(bucketRawFree); err != nil {
			return err
		}
		nextOffset = scanRawAllocCursor(b.Cursor())
		free, err = loadFreeExtentsTx(tx)
		return err
	})
	return nextOffset, free, err
}

func scanRawAllocCursor(c *bbolt.Cursor) int64 {
	var nextOffset int64
	for k, v := c.First(); k != nil; k, v = c.Next() {
		if len(v) != 16 {
			continue
		}
		offset := int64(binary.BigEndian.Uint64(v[0:8]))
		length := int64(binary.BigEndian.Uint64(v[8:16]))
		if offset > 0 && length > 0 && offset <= math.MaxInt64-length {
			if end := offset + length; end > nextOffset {
				nextOffset = end
			}
		}
	}
	return nextOffset
}

func loadFreeExtentsTx(tx *bbolt.Tx) ([]rawExtent, error) {
	b := tx.Bucket(bucketRawFree)
	if b == nil {
		return nil, nil
	}
	var out []rawExtent
	err := b.ForEach(func(k, v []byte) error {
		if len(k) == 8 && len(v) == 8 {
			out = append(out, rawExtent{offset: int64(binary.BigEndian.Uint64(k)), length: int64(binary.BigEndian.Uint64(v))})
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].offset < out[j].offset })
	return out, err
}

func writeFreeExtentsTx(tx *bbolt.Tx, extents []rawExtent) error {
	b := tx.Bucket(bucketRawFree)
	var keys [][]byte
	if err := b.ForEach(func(k, _ []byte) error {
		keys = append(keys, append([]byte(nil), k...))
		return nil
	}); err != nil {
		return err
	}
	for _, k := range keys {
		if err := b.Delete(k); err != nil {
			return err
		}
	}
	for _, e := range extents {
		if e.length <= 0 {
			continue
		}
		var kb, vb [8]byte
		binary.BigEndian.PutUint64(kb[:], uint64(e.offset))
		binary.BigEndian.PutUint64(vb[:], uint64(e.length))
		if err := b.Put(kb[:], vb[:]); err != nil {
			return err
		}
	}
	return nil
}

// mergeExtent inserts extent into sorted free list, coalescing adjacent ranges.
func mergeExtent(extents []rawExtent, add rawExtent) []rawExtent {
	if add.length <= 0 {
		return extents
	}
	extents = append(extents, add)
	sort.Slice(extents, func(i, j int) bool { return extents[i].offset < extents[j].offset })
	merged := make([]rawExtent, 0, len(extents))
	for _, e := range extents {
		if len(merged) == 0 {
			merged = append(merged, e)
			continue
		}
		last := &merged[len(merged)-1]
		if last.offset <= math.MaxInt64-last.length && e.offset <= last.offset+last.length {
			end := e.offset + e.length
			if end > last.offset+last.length {
				last.length = end - last.offset
			}
			continue
		}
		merged = append(merged, e)
	}
	return merged
}

// Close closes the allocation database and the underlying device.
func (r *RawBlobStore) Close() error {
	if err := r.allocDB.Close(); err != nil {
		log.Printf("AUDIT: allocDB.Close() failed: %v", err)
	}
	return r.device.Close()
}

// PutBlob writes a blob into a free extent or the next bump offset. If the
// hash already exists it is a no-op. Data is spooled to a temp file first so
// the exact length is known, existing space is reused, and a write failure
// never updates the allocation table (crash-safe: a crash before the DB commit
// leaks at most the new region, never corrupts a live allocation).
func (r *RawBlobStore) PutBlob(hash string, content io.Reader) (err error) {
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("CRITICAL: Panic recovered in RawBlobStore.PutBlob: %v", rec)
			err = fmt.Errorf("raw: write panic: %v: %w", rec, syscall.EIO)
		}
	}()

	if common.HasPathTraversalChars(hash) {
		return fmt.Errorf("raw: invalid hash contains path traversal characters: %w", syscall.EINVAL)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	var exists bool
	if err = r.allocDB.View(func(tx *bbolt.Tx) error {
		if b := tx.Bucket(bucketRawAlloc); b != nil {
			exists = b.Get([]byte(hash)) != nil
		}
		return nil
	}); err != nil {
		return fmt.Errorf("raw: failed to check existence: %w", err)
	}
	if exists {
		return nil
	}

	spool, err := os.CreateTemp(r.tempDir, "momo-raw-*")
	if err != nil {
		return fmt.Errorf("raw: failed to create spool: %w", syscall.EIO)
	}
	spoolName := spool.Name()
	defer func() {
		_ = spool.Close()
		_ = os.Remove(spoolName)
	}()

	limited := io.LimitReader(content, r.maxObjectSize+1)
	totalWritten, err := io.Copy(spool, limited)
	if err != nil {
		return fmt.Errorf("raw: failed to read content: %w", syscall.EIO)
	}
	if totalWritten > r.maxObjectSize {
		return fmt.Errorf("raw: blob exceeds max object size (%d bytes): %w", r.maxObjectSize, syscall.EFBIG)
	}
	if _, err := spool.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("raw: failed to rewind spool: %w", syscall.EIO)
	}

	if r.nextOffset > math.MaxInt64-r.maxObjectSize {
		return fmt.Errorf("raw: offset %d would overflow with max object size %d: %w", r.nextOffset, r.maxObjectSize, syscall.EIO)
	}
	offset, nextOffset, newFree := r.reserveExtent(totalWritten)
	if offset > math.MaxInt64-totalWritten {
		return fmt.Errorf("raw: offset overflow: %d + %d exceeds MaxInt64: %w", offset, totalWritten, syscall.EIO)
	}
	if err := writeSpoolAt(spool, r.device, offset, totalWritten); err != nil {
		return err
	}

	var alloc [16]byte
	binary.BigEndian.PutUint64(alloc[0:8], uint64(offset))
	binary.BigEndian.PutUint64(alloc[8:16], uint64(totalWritten))
	err = r.allocDB.Update(func(tx *bbolt.Tx) error {
		if perr := tx.Bucket(bucketRawAlloc).Put([]byte(hash), alloc[:]); perr != nil {
			return perr
		}
		return writeFreeExtentsTx(tx, newFree)
	})
	if err != nil {
		return fmt.Errorf("raw: failed to record allocation: %w", syscall.EIO)
	}
	r.nextOffset = nextOffset
	r.free = newFree
	return nil
}

func (r *RawBlobStore) reserveExtent(length int64) (offset, nextOffset int64, free []rawExtent) {
	free = append([]rawExtent(nil), r.free...)
	nextOffset = r.nextOffset
	for i, e := range free {
		if e.length >= length {
			offset = e.offset
			if e.length == length {
				free = append(free[:i], free[i+1:]...)
			} else {
				free[i] = rawExtent{offset: e.offset + length, length: e.length - length}
			}
			return offset, nextOffset, free
		}
	}
	offset = nextOffset
	nextOffset = offset + length
	return offset, nextOffset, free
}

func writeSpoolAt(spool, device *os.File, offset, length int64) error {
	if length == 0 {
		return nil
	}
	if _, err := io.Copy(&rawAtWriter{device: device, offset: offset}, io.LimitReader(spool, length)); err != nil {
		if errors.Is(err, syscall.ENOSPC) {
			return fmt.Errorf("raw: device full: %w", syscall.ENOSPC)
		}
		return fmt.Errorf("raw: failed to write to device: %w", syscall.EIO)
	}
	return nil
}

type rawAtWriter struct {
	device *os.File
	offset int64
}

func (w *rawAtWriter) Write(p []byte) (int, error) {
	n, err := w.device.WriteAt(p, w.offset)
	w.offset += int64(n)
	return n, err
}

// GetBlob reads a blob from the raw device by its content hash.
func (r *RawBlobStore) GetBlob(hash string) (rc io.ReadCloser, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("CRITICAL: Panic recovered in RawBlobStore.GetBlob: %v", rec)
			err = fmt.Errorf("raw: read panic: %v: %w", rec, syscall.EIO)
		}
	}()

	if common.HasPathTraversalChars(hash) {
		return nil, fmt.Errorf("raw: invalid hash contains path traversal characters: %w", syscall.EINVAL)
	}

	var offset, length int64
	var found bool
	err = r.allocDB.View(func(tx *bbolt.Tx) error {
		b := tx.Bucket(bucketRawAlloc)
		if b == nil {
			return nil
		}
		v := b.Get([]byte(hash))
		if v != nil && len(v) == 16 {
			offset = int64(binary.BigEndian.Uint64(v[0:8]))
			length = int64(binary.BigEndian.Uint64(v[8:16]))
			found = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, syscall.ENOENT
	}
	if length <= 0 || length > r.maxObjectSize {
		return nil, fmt.Errorf("raw: invalid blob length %d in alloc table: %w", length, syscall.EIO)
	}
	if offset < 0 {
		return nil, fmt.Errorf("raw: invalid blob offset %d in alloc table: %w", offset, syscall.EIO)
	}
	return io.NopCloser(io.NewSectionReader(r.device, offset, length)), nil
}

// DeleteBlob removes a blob's allocation entry and returns its extent to the
// persisted free list for reuse. Missing blobs are silently ignored.
func (r *RawBlobStore) DeleteBlob(hash string) (err error) {
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("CRITICAL: Panic recovered in RawBlobStore.DeleteBlob: %v", rec)
			err = fmt.Errorf("raw: delete panic: %v: %w", rec, syscall.EIO)
		}
	}()

	if common.HasPathTraversalChars(hash) {
		return fmt.Errorf("raw: invalid hash contains path traversal characters: %w", syscall.EINVAL)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	var newFree []rawExtent
	err = r.allocDB.Update(func(tx *bbolt.Tx) error {
		b := tx.Bucket(bucketRawAlloc)
		if b == nil {
			return nil
		}
		v := b.Get([]byte(hash))
		if len(v) == 16 {
			offset := int64(binary.BigEndian.Uint64(v[0:8]))
			length := int64(binary.BigEndian.Uint64(v[8:16]))
			if offset >= 0 && length > 0 && offset <= math.MaxInt64-length {
				newFree = mergeExtent(append([]rawExtent(nil), r.free...), rawExtent{offset: offset, length: length})
			}
		}
		if derr := b.Delete([]byte(hash)); derr != nil {
			return derr
		}
		return writeFreeExtentsTx(tx, newFree)
	})
	if err != nil {
		return fmt.Errorf("raw: failed to delete allocation: %w", syscall.EIO)
	}
	r.free = newFree
	return nil
}

// SpaceUsage reports live, free-reusable, fragmented and capacity bytes for
// metrics/health (#1460). Device capacity is the device file/block size.
func (r *RawBlobStore) SpaceUsage() (used, free, fragmented, capacity int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.free {
		free += e.length
	}
	fragmented = free
	var live int64
	_ = r.allocDB.View(func(tx *bbolt.Tx) error {
		if b := tx.Bucket(bucketRawAlloc); b != nil {
			_ = b.ForEach(func(_, v []byte) error {
				if len(v) == 16 {
					live += int64(binary.BigEndian.Uint64(v[8:16]))
				}
				return nil
			})
		}
		return nil
	})
	used = live
	capacity = r.nextOffset
	if info, err := r.device.Stat(); err == nil && info.Size() > capacity {
		capacity = info.Size()
	}
	return used, free, fragmented, capacity
}

var _ BlobStore = (*RawBlobStore)(nil)
