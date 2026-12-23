package storage

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sync"
	"syscall"

	"github.com/alsotoes/momo/src/common"
)

// LocalBlobStore implements BlobStore using the local filesystem with
// tiered directory fan-out for content-addressed blob storage.
// Blob path layout: <base>/blobs/ab/cd/ef/<full-hash>
type LocalBlobStore struct {
	base string
	// syncEnabled controls the per-blob fsync inside PutBlob (R3, #931).
	// Default true (historical fully-durable behavior). When the store is
	// configured with an R3 durability barrier the factory disables it so the
	// barrier owns durability at the ack boundary (fsync / group-commit /
	// none) instead of double-fsyncing.
	syncEnabled bool
}

// ⚡ Bolt: pool the 64 KiB write buffer so small PutBlob calls do not allocate
// a fresh buffer per object (small-object writes previously allocated 64 KiB
// for every blob regardless of payload size).
var blobWriterPool = sync.Pool{
	New: func() any { return bufio.NewWriterSize(io.Discard, 64*1024) },
}

func borrowBlobWriter(dst io.Writer) *bufio.Writer {
	w := blobWriterPool.Get().(*bufio.Writer)
	w.Reset(dst)
	return w
}

func releaseBlobWriter(w *bufio.Writer) {
	w.Reset(io.Discard)
	blobWriterPool.Put(w)
}

// NewLocalBlobStore creates a new LocalBlobStore rooted at dataDir.
func NewLocalBlobStore(dataDir string) (*LocalBlobStore, error) {
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create data dir: %w", syscall.EIO)
	}
	return &LocalBlobStore{base: dataDir, syncEnabled: true}, nil
}

// SetSyncEnabled toggles the per-blob fsync inside PutBlob (R3, #931). Used by
// the factory when an R3 durability barrier is installed.
func (b *LocalBlobStore) SetSyncEnabled(on bool) { b.syncEnabled = on }

// SyncBlob fsyncs the file backing hash (R3 fsync barrier, #931).
func (b *LocalBlobStore) SyncBlob(hash string) (err error) {
	var f *os.File
	defer func() {
		if r := recover(); r != nil {
			if f != nil {
				f.Close()
			}
			log.Printf("CRITICAL: Panic recovered in LocalBlobStore.SyncBlob: %v", r)
			err = syscall.EIO
		}
	}()

	blobPath, err := b.blobPath(hash)
	if err != nil {
		return err
	}
	f, err = os.Open(blobPath)
	if err != nil {
		return fmt.Errorf("durability: open blob to sync %s: %w", hash, err)
	}
	defer f.Close()
	if err := f.Sync(); err != nil {
		return fmt.Errorf("durability: fsync blob %s: %w", hash, err)
	}
	return nil
}

// SyncDir fsyncs the parent directory of hash (R3 group-commit barrier): makes
// the blob's atomic rename durable without a per-blob data-file fsync.
func (b *LocalBlobStore) SyncDir(hash string) (err error) {
	var d *os.File
	defer func() {
		if r := recover(); r != nil {
			if d != nil {
				d.Close()
			}
			log.Printf("CRITICAL: Panic recovered in LocalBlobStore.SyncDir: %v", r)
			err = syscall.EIO
		}
	}()

	blobPath, err := b.blobPath(hash)
	if err != nil {
		return err
	}
	d, err = os.Open(filepath.Dir(blobPath))
	if err != nil {
		return fmt.Errorf("durability: open blob dir for %s: %w", hash, err)
	}
	defer d.Close()
	if err := d.Sync(); err != nil {
		return fmt.Errorf("durability: fsync blob dir for %s: %w", hash, err)
	}
	return nil
}

// checkDiskSpace verifies that the filesystem has enough free space for a write.
// Returns syscall.ENOSPC if available blocks are zero or free space is below 1 MiB.
func (b *LocalBlobStore) checkDiskSpace() error {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(b.base, &stat); err != nil {
		return fmt.Errorf("statfs: %w", err)
	}
	// Bavail is the number of free blocks available to unprivileged users.
	// If zero, no space is available.
	if stat.Bavail == 0 {
		return syscall.ENOSPC
	}
	// FreeBytesAvailable is the number of free bytes available to unprivileged users.
	// Reject if less than 1 MiB to avoid writing into a critically full filesystem.
	if stat.Bavail*uint64(stat.Bsize) < 1<<20 {
		return syscall.ENOSPC
	}
	return nil
}

// Compile-time assertion that LocalBlobStore exposes the R3 durability ops.
var _ DurabilityOps = (*LocalBlobStore)(nil)

// PutBlob writes a blob atomically using temp file + rename.
func (b *LocalBlobStore) PutBlob(hash string, content io.Reader) (err error) {
	if err := b.checkDiskSpace(); err != nil {
		return err
	}
	var tmpFile *os.File
	var tmpPath string

	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Panic recovered in LocalBlobStore.PutBlob: %v", r)
			if tmpFile != nil {
				tmpFile.Close()
			}
			if tmpPath != "" {
				os.Remove(tmpPath)
			}
			err = fmt.Errorf("panic in PutBlob: %v: %w", r, syscall.EIO)
		}
	}()

	blobPath, err := b.blobPath(hash)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(blobPath), 0755); err != nil {
		return putBlobFSFailure("create tiered dir", err)
	}

	tmpFile, err = os.CreateTemp(b.base, "blob-*.tmp")
	if err != nil {
		return putBlobFSFailure("create temp file", err)
	}
	tmpPath = tmpFile.Name()

	// ⚡ Bolt: pooled 64 KiB buffered writer (see blobWriterPool).
	writer := borrowBlobWriter(tmpFile)
	if _, err := io.Copy(writer, content); err != nil {
		releaseBlobWriter(writer)
		tmpFile.Close()
		os.Remove(tmpPath)
		// Preserve the real error (e.g. a read error from content, or the
		// write-side syscall like ENOSPC) instead of masking it as EIO,
		// but wrap it so it chains EIO for the caller.
		return fmt.Errorf("storage error: failed to write blob: %v: %w", err, syscall.EIO)
	}

	if err := writer.Flush(); err != nil {
		releaseBlobWriter(writer)
		tmpFile.Close()
		os.Remove(tmpPath)
		return putBlobWriteFailure("flush blob", err)
	}
	releaseBlobWriter(writer)

	// Per-blob fsync is the durable default (R3 fsync mode). The factory
	// disables it when an R3 durability barrier owns durability at the ack
	// boundary (group-commit / none), to avoid double-fsyncing.
	if b.syncEnabled {
		if err := tmpFile.Sync(); err != nil {
			tmpFile.Close()
			os.Remove(tmpPath)
			return putBlobWriteFailure("fsync blob", err)
		}
	}

	if err := tmpFile.Close(); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("storage error: failed to close blob: %w", syscall.EIO)
	}

	if err := os.Rename(tmpPath, blobPath); err != nil {
		os.Remove(tmpPath)
		if os.IsPermission(err) {
			return fmt.Errorf("storage error: failed to commit blob: %w", syscall.EACCES)
		}
		return fmt.Errorf("storage error: failed to commit blob: %w", syscall.EIO)
	}
	return nil
}

// putBlobFSFailure maps a filesystem error to the storage error contract.
func putBlobFSFailure(action string, err error) error {
	if os.IsPermission(err) {
		return fmt.Errorf("storage error: failed to %s: %w", action, syscall.EACCES)
	}
	return putBlobWriteFailure(action, err)
}

func putBlobWriteFailure(action string, err error) error {
	if errors.Is(err, syscall.ENOSPC) {
		return fmt.Errorf("storage error: failed to %s: %w", action, syscall.ENOSPC)
	}
	return fmt.Errorf("storage error: failed to %s: %w", action, syscall.EIO)
}

// GetBlob opens a blob for reading by its content hash.
func (b *LocalBlobStore) GetBlob(hash string) (rc io.ReadCloser, err error) {
	defer common.RecoverErr("LocalBlobStore.GetBlob", &err)

	blobPath, err := b.blobPath(hash)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(blobPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, err
		}
		return nil, fmt.Errorf("storage error: failed to open blob: %w", syscall.EIO)
	}
	return f, nil
}

// DeleteBlob removes a blob by hash. Missing blobs are silently ignored.
func (b *LocalBlobStore) DeleteBlob(hash string) (err error) {
	defer common.RecoverErr("LocalBlobStore.DeleteBlob", &err)

	blobPath, err := b.blobPath(hash)
	if err != nil {
		return err
	}
	err = os.Remove(blobPath)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("storage error: failed to delete blob: %w", syscall.EIO)
	}
	return nil
}

// Close is a no-op for LocalBlobStore.
func (b *LocalBlobStore) Close() error {
	return nil
}

// validateBlobHash enforces a safe single-component alphabet for blob hashes.
// Blob paths are derived from fixed slices of the hash (ab/cd/ef/hash); any
// dot or separator could otherwise create traversal components like "..".
func validateBlobHash(hash string) error {
	if hash == "" {
		return fmt.Errorf("storage error: invalid hash: empty: %w", syscall.EINVAL)
	}
	for i := 0; i < len(hash); i++ {
		c := hash[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' {
			continue
		}
		return fmt.Errorf("storage error: invalid hash: %w", syscall.EINVAL)
	}
	if isDotComponent(hash) {
		return fmt.Errorf("storage error: invalid hash: dot traversal component: %w", syscall.EINVAL)
	}
	if len(hash) >= 6 {
		for _, start := range []int{0, 2, 4} {
			if isDotComponent(hash[start : start+2]) {
				return fmt.Errorf("storage error: invalid hash: dot traversal component: %w", syscall.EINVAL)
			}
		}
	}
	return nil
}

func isDotComponent(part string) bool {
	return part == "." || part == ".."
}

// blobPath transforms a hash into a tiered directory path.
// Hash "abcdef123..." -> "base/blobs/ab/cd/ef/abcdef123..."
func (b *LocalBlobStore) blobPath(hash string) (string, error) {
	if err := validateBlobHash(hash); err != nil {
		return "", err
	}
	var rel string
	if len(hash) < 6 {
		rel = filepath.Join("blobs", hash)
	} else {
		rel = filepath.Join("blobs", hash[0:2], hash[2:4], hash[4:6], hash)
	}
	if !filepath.IsLocal(rel) {
		return "", fmt.Errorf("storage error: invalid blob path: %w", syscall.EINVAL)
	}
	return filepath.Join(b.base, rel), nil
}

// BlobExists reports whether the blob's bytes are physically present.
func (b *LocalBlobStore) BlobExists(hash string) (exists bool, err error) {
	defer common.RecoverErr("LocalBlobStore.BlobExists", &err)
	blobPath, err := b.blobPath(hash)
	if err != nil {
		return false, err
	}
	_, err = os.Stat(blobPath)
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, fmt.Errorf("storage error: failed to stat blob: %w", syscall.EIO)
}

// BlobSize reports a blob's size from its directory entry.
func (b *LocalBlobStore) BlobSize(hash string) (size int64, err error) {
	defer common.RecoverErr("LocalBlobStore.BlobSize", &err)
	blobPath, err := b.blobPath(hash)
	if err != nil {
		return 0, err
	}
	info, err := os.Stat(blobPath)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, err
		}
		return 0, fmt.Errorf("storage error: failed to stat blob: %w", syscall.EIO)
	}
	return info.Size(), nil
}

// WalkBlobs enumerates locally stored blobs. File names are content hashes;
// size and mtime feed the rebalance loop's coldness heuristic (R11).
func (b *LocalBlobStore) WalkBlobs(fn func(hash string, size, modTime int64) error) (err error) {
	defer common.RecoverErr("LocalBlobStore.WalkBlobs", &err)
	root := filepath.Join(b.base, "blobs")
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, werr error) error {
		if werr != nil {
			if os.IsNotExist(werr) {
				return nil
			}
			return werr
		}
		if d.IsDir() {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			return ierr
		}
		return fn(d.Name(), info.Size(), info.ModTime().UnixNano())
	})
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
