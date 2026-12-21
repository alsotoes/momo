package storage

import (
	"bytes"
	"errors"
	"io"
	"syscall"
	"testing"
)

func TestStripedBlobRoundTripAndSmallUnchanged(t *testing.T) {
	dir := t.TempDir()
	blobs, _ := NewLocalBlobStore(dir)
	s, err := newCASStore(dir, blobs)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	if err := s.SetStripeSize(4096); err != nil {
		t.Fatalf("stripe: %v", err)
	}
	if err := s.SetStripeSize(100); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("bad stripe err=%v", err)
	}
	small := []byte("small")
	if err := s.Put("s", "hs", int64(len(small)), "", bytes.NewReader(small)); err != nil {
		t.Fatalf("put small: %v", err)
	}
	large := bytes.Repeat([]byte("L"), 10000)
	if err := s.Put("l", "hl", int64(len(large)), "", bytes.NewReader(large)); err != nil {
		t.Fatalf("put large: %v", err)
	}
	for _, tc := range []struct {
		name string
		want []byte
	}{{"s", small}, {"l", large}} {
		rc, meta, gerr := s.Get(tc.name)
		if gerr != nil || meta.Hash == "" {
			t.Fatalf("get %s: %v", tc.name, gerr)
		}
		got, _ := io.ReadAll(rc)
		_ = rc.Close()
		if !bytes.Equal(got, tc.want) {
			t.Fatalf("%s got len=%d want=%d", tc.name, len(got), len(tc.want))
		}
	}
	_ = s.Close()
	blobs2, _ := NewLocalBlobStore(dir)
	s2, _ := newCASStore(dir, blobs2)
	defer func() { _ = s2.Close() }()
	_ = s2.SetStripeSize(4096)
	rc, _, err := s2.Get("l")
	if err != nil {
		t.Fatalf("get after restart: %v", err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(got, large) {
		t.Fatal("restart striped content mismatch")
	}
}
