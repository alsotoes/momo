package storage

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"go.etcd.io/bbolt"
	"go.uber.org/goleak"
)

func TestCtxReaderCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := newCtxReader(ctx, bytes.NewReader([]byte("x")))
	if _, err := r.Read(make([]byte, 1)); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestApplyTombstoneNewerMissingAndPinned(t *testing.T) {
	defer goleak.VerifyNone(t)
	store, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewCASStore: %v", err)
	}
	defer func() { _ = store.Close() }()

	now := time.Now().UnixNano()
	if err := store.ApplyTombstone("missing", now); err != nil {
		t.Fatalf("missing tombstone: %v", err)
	}
	if err := store.ApplyTombstone("missing", now-1); err != nil {
		t.Fatalf("older tombstone: %v", err)
	}

	content := []byte("pinned")
	hash := "pinnedhash"
	if err := store.Put("pinned.txt", hash, int64(len(content)), "", bytes.NewReader(content)); err != nil {
		t.Fatalf("put: %v", err)
	}
	if err := store.Pin(hash, "tester", "hold", time.Time{}); err != nil {
		t.Fatalf("pin: %v", err)
	}
	if err := store.ApplyTombstone("pinned.txt", now); err != nil {
		t.Fatalf("pinned tombstone: %v", err)
	}
	if _, statErr := os.Stat(store.getBlobPath(hash)); statErr != nil {
		t.Fatalf("pinned blob should remain: %v", statErr)
	}
}

func TestListAndTombstoneRejectCorruptMetadata(t *testing.T) {
	defer goleak.VerifyNone(t)
	store, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewCASStore: %v", err)
	}
	defer func() { _ = store.Close() }()

	content := []byte("corrupt")
	hash := "corrupthash"
	if err := store.Put("corrupt.txt", hash, int64(len(content)), "", bytes.NewReader(content)); err != nil {
		t.Fatalf("put: %v", err)
	}
	if err := store.db.Update(func(tx *bbolt.Tx) error {
		if err := tx.Bucket(bucketObjects).Put([]byte(hash), []byte("bad")); err != nil {
			return err
		}
		return tx.Bucket(bucketNamespace).Put([]byte("ghost.txt"), []byte("ghosthash"))
	}); err != nil {
		t.Fatalf("corrupt: %v", err)
	}
	if _, err := store.List(); err == nil {
		t.Fatal("List should reject corrupt object metadata")
	}
	if err := store.ApplyTombstone("corrupt.txt", time.Now().UnixNano()); err == nil {
		t.Fatal("ApplyTombstone should reject corrupt object metadata")
	}
	if err := store.ApplyTombstone("ghost.txt", time.Now().UnixNano()); err != nil {
		t.Fatalf("ghost tombstone: %v", err)
	}
}
