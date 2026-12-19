package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"sort"
	"sync"
	"time"
)

// ReadCacheStats is the bounded telemetry snapshot for the server read cache (#1466).
type ReadCacheStats struct {
	Enabled     bool
	Entries     int
	Bytes       int64
	MaxBytes    int64
	TTLSeconds  int
	Hits        uint64
	Misses      uint64
	Evictions   uint64
	Expirations uint64
}

type readCacheEntry struct {
	data       []byte
	lastAccess time.Time
	expiry     time.Time
}

// readCache is a bounded in-memory blob read cache. It is a read hint only:
// never a replica, never consulted by scrub/GC/rebuild/replication.
type readCache struct {
	mu          sync.Mutex
	entries     map[string]*readCacheEntry
	bytes       int64
	maxBytes    int64
	ttl         time.Duration
	now         func() time.Time
	hits        uint64
	misses      uint64
	evictions   uint64
	expirations uint64
}

func newReadCache(maxBytes int64, ttl time.Duration) *readCache {
	if maxBytes <= 0 {
		maxBytes = 8 << 20
	}
	if ttl <= 0 {
		ttl = time.Minute
	}
	return &readCache{entries: make(map[string]*readCacheEntry), maxBytes: maxBytes, ttl: ttl, now: time.Now}
}

func (c *readCache) removeExpiredLocked(now time.Time) {
	for h, e := range c.entries {
		if !now.Before(e.expiry) {
			c.bytes -= int64(len(e.data))
			delete(c.entries, h)
			c.expirations++
		}
	}
}

// Get returns a copy of the cached verified bytes for hash.
func (c *readCache) Get(hash string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	e, ok := c.entries[hash]
	if !ok {
		c.misses++
		return nil, false
	}
	if !now.Before(e.expiry) {
		c.bytes -= int64(len(e.data))
		delete(c.entries, hash)
		c.expirations++
		c.misses++
		return nil, false
	}
	e.lastAccess = now
	c.hits++
	out := make([]byte, len(e.data))
	copy(out, e.data)
	return out, true
}

// Put stores verified bytes for hash if they fit within the cache budget and
// the hash matches the bytes. Oversized or corrupt payloads are ignored.
func (c *readCache) Put(hash string, data []byte) bool {
	if int64(len(data)) > c.maxBytes || len(data) == 0 {
		return false
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != hash {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	c.removeExpiredLocked(now)
	if existing, ok := c.entries[hash]; ok {
		c.bytes -= int64(len(existing.data))
		delete(c.entries, hash)
	}
	for c.bytes+int64(len(data)) > c.maxBytes && len(c.entries) > 0 {
		oldestHash := ""
		var oldest time.Time
		for h, e := range c.entries {
			if oldestHash == "" || e.lastAccess.Before(oldest) {
				oldestHash, oldest = h, e.lastAccess
			}
		}
		c.bytes -= int64(len(c.entries[oldestHash].data))
		delete(c.entries, oldestHash)
		c.evictions++
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	c.entries[hash] = &readCacheEntry{data: cp, lastAccess: now, expiry: now.Add(c.ttl)}
	c.bytes += int64(len(cp))
	return true
}

// Remove drops one hash (quarantine, drop, delete, GC).
func (c *readCache) Remove(hash string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.entries[hash]; ok {
		c.bytes -= int64(len(e.data))
		delete(c.entries, hash)
	}
}

// Hashes returns up to limit cached hashes, bounded advertisement input.
func (c *readCache) Hashes(limit int) []string {
	if c == nil || limit <= 0 {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.removeExpiredLocked(c.now())
	out := make([]string, 0, len(c.entries))
	for h := range c.entries {
		out = append(out, h)
	}
	sort.Strings(out)
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (c *readCache) Stats() ReadCacheStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.removeExpiredLocked(c.now())
	return ReadCacheStats{
		Enabled: true, Entries: len(c.entries), Bytes: c.bytes, MaxBytes: c.maxBytes,
		TTLSeconds: int(c.ttl.Seconds()), Hits: c.hits, Misses: c.misses,
		Evictions: c.evictions, Expirations: c.expirations,
	}
}

// EnableReadCache arms the bounded server read cache (#1466). Nil/disabled by default.
func (s *CASStore) EnableReadCache(maxBytes int64, ttl time.Duration) {
	if maxBytes <= 0 || ttl <= 0 {
		return
	}
	s.readCache.Store(newReadCache(maxBytes, ttl))
}

// ReadCacheHashes returns up to limit cached hashes for gossip advertisement.
func (s *CASStore) ReadCacheHashes(limit int) []string {
	c := s.readCache.Load()
	if c == nil {
		return nil
	}
	return c.Hashes(limit)
}

// ReadCacheStats returns the server read-cache telemetry snapshot (#1466).
func (s *CASStore) ReadCacheStats() ReadCacheStats {
	c := s.readCache.Load()
	if c == nil {
		return ReadCacheStats{}
	}
	return c.Stats()
}

// cachedReadCloser accumulates a stream up to the cache budget and stores it
// on clean EOF after re-deriving the content hash. Any short read, error, or
// early Close discards the capture, so a cache entry is never partial or
// unverified.
type cachedReadCloser struct {
	rc      io.ReadCloser
	hash    string
	data    []byte
	aborted bool
	closed  bool
	cache   *readCache
}

func (r *cachedReadCloser) Read(p []byte) (int, error) {
	if r.aborted || r.closed {
		return r.rc.Read(p)
	}
	n, err := r.rc.Read(p)
	if n > 0 && len(r.data)+n <= int(r.cache.maxBytes) {
		r.data = append(r.data, p[:n]...)
	} else if n > 0 {
		r.aborted = true
		r.data = nil
	}
	if err == io.EOF {
		if !r.aborted && len(r.data) > 0 {
			r.cache.Put(r.hash, r.data)
		}
		r.data = nil
	}
	return n, err
}

func (r *cachedReadCloser) Close() error {
	if !r.closed {
		r.closed = true
		r.data = nil
	}
	return r.rc.Close()
}

func (s *CASStore) removeReadCache(hash string) {
	if c := s.readCache.Load(); c != nil {
		c.Remove(hash)
	}
}

// cachedRead serves verified cached bytes on a hit, counting the miss otherwise.
func (s *CASStore) cachedRead(hash string) (io.ReadCloser, bool) {
	c := s.readCache.Load()
	if c == nil {
		return nil, false
	}
	data, ok := c.Get(hash)
	if !ok {
		return nil, false
	}
	return io.NopCloser(newBytesReader(data)), true
}

// wrapReadCacheStream wraps a stream to populate the cache on clean full read.
func (s *CASStore) wrapReadCacheStream(hash string, rc io.ReadCloser) io.ReadCloser {
	c := s.readCache.Load()
	if c == nil {
		return rc
	}
	return &cachedReadCloser{rc: rc, hash: hash, cache: c}
}

// bytesReader avoids importing bytes just for a tiny adapter in this file.
type bytesReader struct {
	data []byte
	pos  int
}

func newBytesReader(b []byte) *bytesReader { return &bytesReader{data: b} }

func (r *bytesReader) Read(p []byte) (int, error) {
	if r.pos >= len(r.data) {
		return 0, io.EOF
	}
	n := copy(p, r.data[r.pos:])
	r.pos += n
	return n, nil
}
