package client

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
)

func cacheTestConfig(dir string, maxBytes int64, ttl int) common.Configuration {
	cfg := common.Configuration{}
	cfg.ClientCache.Enabled = true
	cfg.ClientCache.Dir = dir
	cfg.ClientCache.MaxBytes = maxBytes
	cfg.ClientCache.TTLSeconds = ttl
	cfg.Global.EncryptionTenant = "tenant-a"
	return cfg
}

func TestClientCachePersistHitCorruptExpireEvict(t *testing.T) {
	dir := t.TempDir()
	cfg := cacheTestConfig(dir, 64, 60)
	payload := []byte("persistent-payload")
	h := common.HashBytes(payload)
	name := "object-name"

	// Miss before write.
	if _, ok := clientCacheLookup(cfg, name, h); ok {
		t.Fatal("expected miss")
	}
	clientCacheStore(cfg, name, h, payload)
	// Fresh lookup with a new config instance simulates process restart.
	if got, ok := clientCacheLookup(cacheTestConfig(dir, 64, 60), name, h); !ok || string(got) != string(payload) {
		t.Fatalf("persistent hit got %q ok=%v", got, ok)
	}

	// Corrupt the cache file -> miss + removed + corruption counter.
	path, err := clientCachePath(cfg, name, h)
	if err != nil {
		t.Fatalf("path: %v", err)
	}
	before := GetClientCacheStats().Corruptions
	if err := os.WriteFile(path, []byte("corrupted"), 0o600); err != nil {
		t.Fatalf("write corrupt: %v", err)
	}
	if _, ok := clientCacheLookup(cfg, name, h); ok {
		t.Fatal("corrupt cache must miss")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("corrupt entry must be removed")
	}
	if GetClientCacheStats().Corruptions <= before {
		t.Fatal("corruption must be counted")
	}

	// Expiry by old mtime.
	clientCacheStore(cfg, name, h, payload)
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	if _, ok := clientCacheLookup(cfg, name, h); ok {
		t.Fatal("expired cache must miss")
	}

	// Tenant isolation: another tenant key must miss.
	cfgB := cacheTestConfig(dir, 64, 60)
	cfgB.Global.EncryptionTenant = "tenant-b"
	clientCacheStore(cfg, name, h, payload)
	if _, ok := clientCacheLookup(cfgB, name, h); ok {
		t.Fatal("tenant B must not see tenant A entry")
	}

	// Eviction under a tiny byte budget.
	smallCfg := cacheTestConfig(t.TempDir(), 6, 60)
	a, b := []byte("aaaa"), []byte("bbbb")
	clientCacheStore(smallCfg, "a", common.HashBytes(a), a)
	time.Sleep(2 * time.Millisecond)
	clientCacheStore(smallCfg, "b", common.HashBytes(b), b)
	if _, ok := clientCacheLookup(smallCfg, "a", common.HashBytes(a)); ok {
		t.Fatal("oldest entry should be evicted")
	}
	if _, ok := clientCacheLookup(smallCfg, "b", common.HashBytes(b)); !ok {
		t.Fatal("newest entry should remain")
	}
}

func TestClientCacheEligibleAndRemove(t *testing.T) {
	cfg := cacheTestConfig(t.TempDir(), 64, 60)
	if clientCacheEligible(cfg, "short") || clientCacheEligible(cfg, strings.Repeat("z", 64)) {
		t.Fatal("invalid hashes must not be eligible")
	}
	payload := []byte("remove-me")
	h := common.HashBytes(payload)
	clientCacheStore(cfg, "n", h, payload)
	clientCacheRemove(cfg, "n", h)
	if _, ok := clientCacheLookup(cfg, "n", h); ok {
		t.Fatal("removed entry must miss")
	}
	if dir, err := clientCacheDir(cacheTestConfig("", 64, 60)); err != nil || dir == "" {
		t.Fatalf("default cache dir: %q err=%v", dir, err)
	}
}

func TestClientCacheStoreRejectsInvalid(t *testing.T) {
	cfg := cacheTestConfig(t.TempDir(), 4, 60)
	// Oversized payload is ignored.
	big := []byte("too-long")
	clientCacheStore(cfg, "n", common.HashBytes(big), big)
	// Hash mismatch is ignored.
	clientCacheStore(cfg, "n", common.HashBytes([]byte("other")), big[:1])
	// Invalid content hash never creates files.
	clientCacheStore(cfg, "n", "bad", []byte("x"))
	if _, err := os.Stat(filepath.Join(cfg.ClientCache.Dir, "blobs")); !os.IsNotExist(err) {
		t.Fatal("invalid stores must not create cache entries")
	}
	if dir, err := clientCacheDir(common.Configuration{ClientCache: common.ConfigurationClientCache{Dir: ""}}); err != nil || dir == "" {
		t.Fatalf("default dir: %q %v", dir, err)
	}
}

func TestClientCacheOPRFDisabled(t *testing.T) {
	cfg := cacheTestConfig(t.TempDir(), 64, 60)
	cfg.Global.OPRFEnabled = true
	payload := []byte("oprf")
	h := common.HashBytes(payload)
	clientCacheStore(cfg, "n", h, payload)
	if _, ok := clientCacheLookup(cfg, "n", h); ok {
		t.Fatal("cache must be disabled under OPRF")
	}
	if _, err := os.Stat(filepath.Join(cfg.ClientCache.Dir, "blobs")); !os.IsNotExist(err) {
		t.Fatal("cache must not create files under OPRF")
	}
}
