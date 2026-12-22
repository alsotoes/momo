package storage

import (
	"bytes"
	"io"
	"testing"
)

// BenchmarkCASStoreGetMeta measures the metadata-only read path used by HEAD
// and query handlers (GetMeta must not open the blob).
func BenchmarkCASStoreGetMeta(b *testing.B) {
	s, err := NewCASStore(b.TempDir())
	if err != nil {
		b.Fatalf("NewCASStore: %v", err)
	}
	defer func() { _ = s.Close() }()
	if err := s.Put("bench/obj", "hash-bench", 4, "", bytes.NewReader([]byte("data"))); err != nil {
		b.Fatalf("Put: %v", err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := s.GetMeta("bench/obj"); err != nil {
			b.Fatalf("GetMeta: %v", err)
		}
	}
}

// BenchmarkCASStoreGet measures the full local CAS read path (hash lookup,
// blob open, metadata read); verify-on-read disabled to isolate metadata/IO
// overhead.
func BenchmarkCASStoreGet(b *testing.B) {
	s, err := NewCASStore(b.TempDir())
	if err != nil {
		b.Fatalf("NewCASStore: %v", err)
	}
	defer func() { _ = s.Close() }()
	s.VerifyOnRead = false
	if err := s.Put("bench/obj", "hash-bench", 4, "", bytes.NewReader([]byte("data"))); err != nil {
		b.Fatalf("Put: %v", err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rc, _, gerr := s.Get("bench/obj")
		if gerr != nil {
			b.Fatalf("Get: %v", gerr)
		}
		_, _ = io.Copy(io.Discard, rc)
		_ = rc.Close()
	}
}
