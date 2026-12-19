package storage

import (
	"errors"
	"fmt"
	"io"
	"syscall"

	"github.com/alsotoes/momo/src/common"
)

// BlobInfo describes one locally stored blob, for the rebalance loop (R11).
type BlobInfo struct {
	Hash    string
	Size    int64
	ModTime int64 // unix nano, used as the coldness proxy
}

// blobSizer is the optional seam for backends that can report a blob's size
// without reading it (lets rebalance stream instead of buffering, R11).
type blobSizer interface {
	BlobSize(hash string) (int64, error)
}

// blobWalker is the Rule 74 seam for backends that can enumerate their own
// bytes. Backends that cannot (S3, raw) simply do not support rebalancing.
type blobWalker interface {
	WalkBlobs(fn func(hash string, size, modTime int64) error) error
}

// ListBlobs returns every blob physically stored by this node. It fails with
// ENOTSUP when the backend cannot enumerate blobs.
func (s *CASStore) ListBlobs() (blobs []BlobInfo, err error) {
	defer common.RecoverErr("CASStore.ListBlobs", &err)
	walker, ok := s.blobs.(blobWalker)
	if !ok {
		return nil, fmt.Errorf("blob backend cannot enumerate blobs: %w", syscall.ENOTSUP)
	}
	err = walker.WalkBlobs(func(hash string, size, modTime int64) error {
		blobs = append(blobs, BlobInfo{Hash: hash, Size: size, ModTime: modTime})
		return nil
	})
	return blobs, err
}

// BlobExists reports whether the blob's bytes are physically present locally.
// It prefers the backend's cheap presence seam and falls back to opening the
// blob. Used by the R11 failure-domain probe to learn live replica locations
// (#1260) without transferring bytes.
func (s *CASStore) BlobExists(hash string) (exists bool, err error) {
	defer common.RecoverErr("CASStore.BlobExists", &err)
	if hash == "" {
		return false, fmt.Errorf("empty blob hash: %w", syscall.EINVAL)
	}
	if p, ok := s.blobs.(blobPresence); ok {
		return p.BlobExists(hash)
	}
	rc, gerr := s.blobs.GetBlob(hash)
	if gerr != nil {
		return false, nil
	}
	_ = rc.Close()
	return true, nil
}

// errStopBlobWalk aborts a WalkBlobs enumeration once enough entries were
// collected; ListBlobsLimited swallows it.
var errStopBlobWalk = errors.New("blob walk limit reached")

// ListBlobsLimited returns at most limit local blobs, stopping the backend walk
// as soon as that many are collected. Use it for passes that only need a
// bounded sample (R11 domain spread); it avoids materializing and sorting the
// node's whole blob set.
func (s *CASStore) ListBlobsLimited(limit int) (blobs []BlobInfo, err error) {
	defer common.RecoverErr("CASStore.ListBlobsLimited", &err)
	if limit <= 0 {
		return nil, nil
	}
	walker, ok := s.blobs.(blobWalker)
	if !ok {
		return nil, fmt.Errorf("blob backend cannot enumerate blobs: %w", syscall.ENOTSUP)
	}
	walkErr := walker.WalkBlobs(func(hash string, size, modTime int64) error {
		blobs = append(blobs, BlobInfo{Hash: hash, Size: size, ModTime: modTime})
		if len(blobs) >= limit {
			return errStopBlobWalk
		}
		return nil
	})
	if walkErr != nil && !errors.Is(walkErr, errStopBlobWalk) {
		return nil, walkErr
	}
	return blobs, nil
}

// GetBlobByHash opens the local copy of a blob by content hash. It bypasses
// namespace metadata: the rebalance loop works on physical bytes.
func (s *CASStore) GetBlobByHash(hash string) (rc io.ReadCloser, err error) {
	defer common.RecoverErr("CASStore.GetBlobByHash", &err)
	return s.blobs.GetBlob(hash)
}

// BlobSize returns the on-disk size of a blob, or ENOTSUP when the backend
// cannot report it.
func (s *CASStore) BlobSize(hash string) (size int64, err error) {
	defer common.RecoverErr("CASStore.BlobSize", &err)
	sizer, ok := s.blobs.(blobSizer)
	if !ok {
		return 0, fmt.Errorf("blob backend cannot report sizes: %w", syscall.ENOTSUP)
	}
	return sizer.BlobSize(hash)
}

// DropBlob removes the local copy of a blob's bytes without touching metadata.
// The rebalance loop calls it only after a peer acknowledged holding the blob,
// so the object stays readable through the survivor path (R2-C1).
func (s *CASStore) DropBlob(hash string) (err error) {
	defer common.RecoverErr("CASStore.DropBlob", &err)
	s.RecordHeatEviction(hash)
	s.ClearAccessHeat(hash)
	s.removeReadCache(hash)
	return s.blobs.DeleteBlob(hash)
}
