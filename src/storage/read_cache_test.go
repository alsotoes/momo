package storage

import (
	"bytes"
	"io"
	"strings"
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

func TestReadCacheHashesRemoveAndBounds(t *testing.T) {
	c := newReadCache(8, time.Minute)
	if c.Put("", []byte("x")) {
		t.Fatal("empty hash must not cache")
	}
	if c.Put(strings.Repeat("a", 64), make([]byte, 9)) {
		t.Fatal("oversized entry must not cache")
	}
	a, b := []byte("aa"), []byte("bb")
	ha, hb := common.HashBytes(a), common.HashBytes(b)
	c.Put(ha, a)
	c.Put(hb, b)
	hashes := c.Hashes(1)
	if len(hashes) != 1 {
		t.Fatalf("Hashes(1) = %v", hashes)
	}
	if lim := c.Hashes(0); lim != nil {
		t.Fatalf("Hashes(0) = %v", lim)
	}
	c.Remove(ha)
	if _, ok := c.Get(ha); ok {
		t.Fatal("removed entry must miss")
	}
	if st := c.Stats(); st.Entries != 1 || st.Misses == 0 {
		t.Fatalf("stats after remove: %+v", st)
	}
}

func TestReadCacheStreamAbortAndHashes(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer func() { _ = s.Close() }()
	payload := []byte("too-big-for-tiny-cache")
	h := common.HashBytes(payload)
	if err := s.Put("obj", h, int64(len(payload)), "", bytes.NewReader(payload)); err != nil {
		t.Fatalf("put: %v", err)
	}
	s.EnableReadCache(4, time.Minute) // payload exceeds budget: capture must abort
	rc, err := s.openVerifiedBlob(h)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(got, payload) {
		t.Fatal("oversized read must still return bytes")
	}
	if st := s.ReadCacheStats(); st.Entries != 0 {
		t.Fatalf("oversized payload must not cache: %+v", st)
	}
	if hashes := s.ReadCacheHashes(8); len(hashes) != 0 {
		t.Fatalf("hashes = %v", hashes)
	}
	// Arm a cache manually, then verify Hashes/read-cache metadata.
	s.EnableReadCache(0, 0) // invalid bounds ignored
	s.EnableReadCache(64, time.Minute)
	c := s.readCache.Load()
	a := []byte("aaaa")
	c.Put(common.HashBytes(a), a)
	if hashes := s.ReadCacheHashes(8); len(hashes) != 1 || hashes[0] != common.HashBytes(a) {
		t.Fatalf("hashes = %v", hashes)
	}
	// Short read/Close before EOF must not populate.
	rc2 := &cachedReadCloser{rc: io.NopCloser(strings.NewReader("partial")), hash: h, cache: c}
	_, _ = rc2.Read(make([]byte, 2))
	_ = rc2.Close()
	if _, ok := c.Get(h); ok {
		t.Fatal("partial read must not cache")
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
