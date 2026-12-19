package storage

import (
	"bytes"
	"errors"
	"syscall"
	"testing"
)

func newSearchStore(t *testing.T) *CASStore {
	t.Helper()
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	put := func(name, hash string, size int, path string, ts int64) {
		t.Helper()
		body := bytes.Repeat([]byte("x"), size)
		if _, perr := s.PutWithTimestamp(name, hash, int64(size), path, bytes.NewReader(body), ts); perr != nil {
			t.Fatalf("put %s: %v", name, perr)
		}
	}
	put("logs/a.txt", "h1", 5, "logs", 100)
	put("logs/b.txt", "h2", 10, "logs", 200)
	put("data/c.bin", "h3", 20, "data", 300)
	return s
}

func TestSearchMetadataNameAndPrefix(t *testing.T) {
	s := newSearchStore(t)
	got, err := s.SearchMetadata(MetadataFilter{Prefix: "logs/", Suffix: ".txt"})
	if err != nil || len(got) != 2 || got[0].Name != "logs/a.txt" || got[1].Name != "logs/b.txt" {
		t.Fatalf("prefix/suffix got=%+v err=%v", got, err)
	}
	got, err = s.SearchMetadata(MetadataFilter{Limit: 1})
	if err != nil || len(got) != 1 {
		t.Fatalf("limit got=%d err=%v", len(got), err)
	}
}

func TestSearchMetadataSizeTimeHash(t *testing.T) {
	s := newSearchStore(t)
	got, err := s.SearchMetadata(MetadataFilter{MinSize: 10, MaxSize: 15})
	if err != nil || len(got) != 1 || got[0].Hash != "h2" {
		t.Fatalf("size got=%+v err=%v", got, err)
	}
	got, err = s.SearchMetadata(MetadataFilter{FromTime: 150, ToTime: 250})
	if err != nil || len(got) != 1 || got[0].Hash != "h2" {
		t.Fatalf("time got=%+v err=%v", got, err)
	}
	got, err = s.SearchMetadata(MetadataFilter{Hash: "h3"})
	if err != nil || len(got) != 1 || got[0].Name != "data/c.bin" || got[0].RemotePath != "data" {
		t.Fatalf("hash got=%+v err=%v", got, err)
	}
}

func TestSearchMetadataValidation(t *testing.T) {
	s, _ := NewCASStore(t.TempDir())
	defer func() { _ = s.Close() }()
	if _, err := s.SearchMetadata(MetadataFilter{MinSize: -1}); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("bad size err=%v", err)
	}
	if _, err := s.SearchMetadata(MetadataFilter{FromTime: -1}); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("bad time err=%v", err)
	}
}
