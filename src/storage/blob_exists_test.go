package storage

import (
	"bytes"
	"errors"
	"io"
	"syscall"
	"testing"
)

// plainBlobStore implements BlobStore but NOT blobPresence, exercising the
// fallback path in CASStore.BlobExists.
type plainBlobStore struct {
	data map[string][]byte
}

func (p *plainBlobStore) PutBlob(hash string, r io.Reader) error {
	d, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	p.data[hash] = d
	return nil
}

func (p *plainBlobStore) GetBlob(hash string) (io.ReadCloser, error) {
	d, ok := p.data[hash]
	if !ok {
		return nil, syscall.ENOENT
	}
	return io.NopCloser(bytes.NewReader(d)), nil
}

func (p *plainBlobStore) DeleteBlob(hash string) error {
	delete(p.data, hash)
	return nil
}

func (p *plainBlobStore) Close() error { return nil }

func TestCASStore_BlobExists_PresenceSeam(t *testing.T) {
	store, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewCASStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	payload := []byte("presence")
	hash := contentHash(payload)
	if err := store.Put("n", hash, int64(len(payload)), "", bytes.NewReader(payload)); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if ok, err := store.BlobExists(hash); err != nil || !ok {
		t.Fatalf("BlobExists present: ok=%v err=%v", ok, err)
	}
	if ok, err := store.BlobExists(contentHash([]byte("absent"))); err != nil || ok {
		t.Fatalf("BlobExists absent: ok=%v err=%v", ok, err)
	}
	if _, err := store.BlobExists(""); !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("BlobExists empty: got %v, want EINVAL", err)
	}
}

func TestCASStore_BlobExists_FallbackWithoutSeam(t *testing.T) {
	hash := contentHash([]byte("fallback"))
	store := &CASStore{blobs: &plainBlobStore{data: map[string][]byte{hash: []byte("fallback")}}}

	if ok, err := store.BlobExists(hash); err != nil || !ok {
		t.Fatalf("fallback present: ok=%v err=%v", ok, err)
	}
	// A backend that cannot open a missing blob reports absent, not an error.
	if ok, err := store.BlobExists(contentHash([]byte("missing"))); err != nil || ok {
		t.Fatalf("fallback absent: ok=%v err=%v", ok, err)
	}
}
