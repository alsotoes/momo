package storage

import (
	"errors"
	"fmt"
	"io"
	"syscall"
	"testing"
)

// limitedWalker is a BlobStore that also enumerates blobs, counting how many
// the caller actually pulled.
type limitedWalker struct {
	total  int
	walked int
}

func (w *limitedWalker) WalkBlobs(fn func(hash string, size, modTime int64) error) error {
	for i := 0; i < w.total; i++ {
		w.walked++
		if err := fn(fmt.Sprintf("%064d", i), 1, int64(i)); err != nil {
			return err
		}
	}
	return nil
}

func (w *limitedWalker) PutBlob(string, io.Reader) error       { return nil }
func (w *limitedWalker) GetBlob(string) (io.ReadCloser, error) { return nil, syscall.ENOENT }
func (w *limitedWalker) DeleteBlob(string) error               { return nil }
func (w *limitedWalker) Close() error                          { return nil }

func TestListBlobsLimitedStopsEarly(t *testing.T) {
	w := &limitedWalker{total: 1000}
	s := &CASStore{blobs: w}
	blobs, err := s.ListBlobsLimited(3)
	if err != nil {
		t.Fatalf("ListBlobsLimited: %v", err)
	}
	if len(blobs) != 3 {
		t.Fatalf("got %d blobs, want 3", len(blobs))
	}
	if w.walked != 3 {
		t.Fatalf("walked %d entries, want 3 (walk must stop at the limit)", w.walked)
	}
}

func TestListBlobsLimitedZeroLimit(t *testing.T) {
	w := &limitedWalker{total: 5}
	s := &CASStore{blobs: w}
	blobs, err := s.ListBlobsLimited(0)
	if err != nil || len(blobs) != 0 {
		t.Fatalf("limit 0: blobs=%v err=%v", blobs, err)
	}
	if w.walked != 0 {
		t.Fatalf("limit 0 walked %d entries, want 0", w.walked)
	}
}

func TestListBlobsLimitedUnsupported(t *testing.T) {
	s := &CASStore{blobs: &plainBlobStore{data: map[string][]byte{}}}
	if _, err := s.ListBlobsLimited(1); !errors.Is(err, syscall.ENOTSUP) {
		t.Fatalf("non-walker backend: got %v, want ENOTSUP", err)
	}
}
