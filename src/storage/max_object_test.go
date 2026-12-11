package storage

import (
	"bytes"
	"errors"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/alsotoes/momo/src/common"
)

func TestS3BlobStoreMaxObjectSize(t *testing.T) {
	base := common.ConfigurationStorage{
		S3Endpoint: "https://s3.example.test", S3Bucket: "b",
		S3AccessKey: "a", S3SecretKey: "s",
	}
	store, err := NewS3BlobStore(base)
	if err != nil {
		t.Fatalf("default: %v", err)
	}
	if store.maxObjectSize != common.DefaultMaxObjectSize {
		t.Fatalf("default max = %d", store.maxObjectSize)
	}

	base.MaxObjectSize = 20 * common.GiB
	store, err = NewS3BlobStore(base)
	if err != nil {
		t.Fatalf("override: %v", err)
	}
	if store.maxObjectSize != 20*common.GiB {
		t.Fatalf("override max = %d", store.maxObjectSize)
	}
}

func TestRawBlobStoreMaxObjectSize(t *testing.T) {
	dir := t.TempDir()
	device := filepath.Join(dir, "dev")
	cfg := common.ConfigurationStorage{
		Backend: "raw", RawDevicePath: device, MaxObjectSize: 4,
	}
	store, err := NewRawBlobStore(cfg, &common.Daemon{Data: dir, Drive: device})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = store.Close() }()

	if store.maxObjectSize != 4 {
		t.Fatalf("max = %d", store.maxObjectSize)
	}
	if err := store.PutBlob("h", bytes.NewReader([]byte("1234"))); err != nil {
		t.Fatalf("at-limit put: %v", err)
	}
	err = store.PutBlob("h2", bytes.NewReader([]byte("12345")))
	if !errors.Is(err, syscall.EFBIG) {
		t.Fatalf("oversize put err = %v, want EFBIG", err)
	}
}
