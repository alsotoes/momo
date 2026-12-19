package storage

import (
	"bytes"
	"errors"
	"syscall"
	"testing"
)

func TestBucketSnapshotCreateRestoreAndDelete(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer func() { _ = s.Close() }()
	put := func(name, hash string, body string, ts int64) {
		t.Helper()
		if _, perr := s.PutWithTimestamp(name, hash, int64(len(body)), "p", bytes.NewReader([]byte(body)), ts); perr != nil {
			t.Fatalf("put %s: %v", name, perr)
		}
	}
	put("b/one", "h1", "one", 10)
	put("b/two", "h2", "two", 20)
	put("other/x", "h3", "x", 30)
	snap, err := s.CreateBucketSnapshot("b")
	if err != nil || snap.Objects != 2 || snap.Bucket != "b" {
		t.Fatalf("snap=%+v err=%v", snap, err)
	}
	put("b/three", "h4", "three", 40)
	if err := s.Delete("b/one"); err != nil {
		t.Fatalf("delete one: %v", err)
	}
	list, err := s.ListBucketSnapshots("b")
	if err != nil || len(list) != 1 {
		t.Fatalf("list=%v err=%v", list, err)
	}
	restored, err := s.RestoreBucketSnapshot(snap.ID)
	if err != nil || restored != 2 {
		t.Fatalf("restore=%d err=%v", restored, err)
	}
	got, err := s.SearchMetadata(MetadataFilter{Prefix: "b/"})
	if err != nil || len(got) != 2 {
		t.Fatalf("after restore got=%+v err=%v", got, err)
	}
	if err := s.DeleteBucketSnapshot(snap.ID); err != nil {
		t.Fatalf("delete snap: %v", err)
	}
	if list, _ := s.ListBucketSnapshots("b"); len(list) != 0 {
		t.Fatalf("list after delete=%v", list)
	}
}

func TestBucketSnapshotValidationAndMissing(t *testing.T) {
	s, _ := NewCASStore(t.TempDir())
	defer func() { _ = s.Close() }()
	if _, err := s.CreateBucketSnapshot(""); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("bad bucket err=%v", err)
	}
	if _, err := s.CreateBucketSnapshot("a/b"); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("slash bucket err=%v", err)
	}
	if _, err := s.RestoreBucketSnapshot("missing"); err == nil || !errors.Is(err, syscall.ENOENT) {
		t.Fatalf("missing restore err=%v", err)
	}
	if err := s.DeleteBucketSnapshot("missing"); err == nil || !errors.Is(err, syscall.ENOENT) {
		t.Fatalf("delete missing err=%v", err)
	}
}
