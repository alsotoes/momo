package storage

import (
	"bytes"
	"io"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
)

func TestReadCacheHitMissEvictExpireAndCorrupt(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer func() { _ = s.Close() }()
	s.EnableReadCache(64, time.Minute)
	small := []byte("cache-me")
	h := common.HashBytes(small)
	_ = s.readCache.Load().Put(h, []byte("corrupt"))
	if _, ok := s.readCache.Load().Get(h); ok {
		t.Fatal("corrupt bytes must not be cached")
	}
	if !s.readCache.Load().Put(h, small) {
		t.Fatal("valid bytes should cache")
	}
	if got, ok := s.readCache.Load().Get(h); !ok || !bytes.Equal(got, small) {
		t.Fatalf("hit = %q %v", got, ok)
	}
	// Miss and eviction with a tiny budget (two 4-byte entries exceed 6).
	s.EnableReadCache(6, time.Minute)
	a := []byte("aaaa")
	b := []byte("bbbb")
	s.readCache.Load().Put(common.HashBytes(a), a)
	time.Sleep(time.Millisecond)
	s.readCache.Load().Put(common.HashBytes(b), b)
	if _, ok := s.readCache.Load().Get(common.HashBytes(a)); ok {
		t.Fatal("oldest entry should be evicted")
	}
	st := s.ReadCacheStats()
	if !st.Enabled || st.Evictions == 0 || st.Bytes > 6 || st.Entries > 2 {
		t.Fatalf("unexpected stats: %+v", st)
	}
	// Expiration.
	s.EnableReadCache(64, time.Second)
	c := s.readCache.Load()
	c.now = func() time.Time { return time.Unix(1000, 0) }
	c.Put(common.HashBytes(a), a)
	c.now = func() time.Time { return time.Unix(1002, 0) }
	if _, ok := c.Get(common.HashBytes(a)); ok {
		t.Fatal("expired entry must miss")
	}
	if c.Stats().Expirations == 0 {
		t.Fatal("expiration must be counted")
	}
}

func TestOpenVerifiedBlobReadCacheRoundTripAndQuarantineClear(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer func() { _ = s.Close() }()
	payload := []byte("cached-local-payload")
	h := common.HashBytes(payload)
	if err := s.Put("obj", h, int64(len(payload)), "", bytes.NewReader(payload)); err != nil {
		t.Fatalf("put: %v", err)
	}
	s.EnableReadCache(1<<20, time.Minute)
	rc, err := s.openVerifiedBlob(h)
	if err != nil {
		t.Fatalf("open1: %v", err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(got, payload) {
		t.Fatalf("open1 bytes mismatch")
	}
	rc, err = s.openVerifiedBlob(h)
	if err != nil {
		t.Fatalf("open2: %v", err)
	}
	got, _ = io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(got, payload) {
		t.Fatalf("open2 bytes mismatch")
	}
	st := s.ReadCacheStats()
	if st.Hits == 0 || st.Entries != 1 || st.Bytes != int64(len(payload)) {
		t.Fatalf("expected cache hit after first full read: %+v", st)
	}
	if err := s.quarantineMark(h); err != nil {
		t.Fatalf("quarantine: %v", err)
	}
	if s.ReadCacheStats().Entries != 0 {
		t.Fatal("quarantine must clear cache entry")
	}
}

func TestReadCacheDisabledNoOp(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer func() { _ = s.Close() }()
	if st := s.ReadCacheStats(); st.Enabled || st.Entries != 0 {
		t.Fatalf("disabled cache stats: %+v", st)
	}
	payload := []byte("no-cache")
	h := common.HashBytes(payload)
	if err := s.Put("obj", h, int64(len(payload)), "", bytes.NewReader(payload)); err != nil {
		t.Fatalf("put: %v", err)
	}
	rc, err := s.openVerifiedBlob(h)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	_, _ = io.ReadAll(rc)
	_ = rc.Close()
	if st := s.ReadCacheStats(); st.Enabled || st.Misses != 0 {
		t.Fatalf("disabled cache must stay untouched: %+v", st)
	}
}
