package storage

import (
	"bytes"
	"errors"
	"io"
	"syscall"
	"testing"
)

func TestInlineSmallBlobsRoundTripAndRestart(t *testing.T) {
	dir := t.TempDir()
	blobs, err := NewLocalBlobStore(dir)
	if err != nil {
		t.Fatalf("local: %v", err)
	}
	s, err := newCASStore(dir, blobs)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	if err := s.SetInlineMaxSize(64); err != nil {
		t.Fatalf("inline size: %v", err)
	}
	if err := s.SetInlineMaxSize(65537); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("bad inline size err=%v", err)
	}
	body := []byte("tiny-inline")
	if err := s.Put("a/tiny", "h-inline", int64(len(body)), "", bytes.NewReader(body)); err != nil {
		t.Fatalf("put small: %v", err)
	}
	// Verify payload is in inline bucket, not blob files.
	if _, serr := blobs.GetBlob("h-inline"); serr == nil {
		t.Fatal("small blob should not be written to blob backend")
	}
	rc, meta, err := s.Get("a/tiny")
	if err != nil || meta.Hash != "h-inline" {
		t.Fatalf("get inline: %v meta=%+v", err, meta)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(got, body) {
		t.Fatalf("inline body=%q", got)
	}
	large := bytes.Repeat([]byte("L"), 100)
	if err := s.Put("a/large", "h-large", 100, "", bytes.NewReader(large)); err != nil {
		t.Fatalf("put large: %v", err)
	}
	if _, serr := blobs.GetBlob("h-large"); serr != nil {
		t.Fatalf("large blob should use backend: %v", serr)
	}
	_ = s.Close()
	_ = dir
}

func TestInlineSmallBlobsSurviveRestart(t *testing.T) {
	dir := t.TempDir()
	blobs, _ := NewLocalBlobStore(dir)
	s, _ := newCASStore(dir, blobs)
	_ = s.SetInlineMaxSize(64)
	body := []byte("tiny-inline")
	if err := s.Put("a/tiny", "h-inline", int64(len(body)), "", bytes.NewReader(body)); err != nil {
		t.Fatalf("put small: %v", err)
	}
	_ = s.Close()
	blobs2, _ := NewLocalBlobStore(dir)
	s2, err := newCASStore(dir, blobs2)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = s2.Close() }()
	_ = s2.SetInlineMaxSize(64)
	rc, _, err := s2.Get("a/tiny")
	if err != nil {
		t.Fatalf("get after restart: %v", err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(got, body) {
		t.Fatalf("restart body=%q", got)
	}
}
