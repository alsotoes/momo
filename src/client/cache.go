package client

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alsotoes/momo/src/common"
)

// ClientCacheStats is the bounded client persistent cache telemetry (#1466).
type ClientCacheStats struct {
	Hits        uint64 `json:"hits"`
	Misses      uint64 `json:"misses"`
	Evictions   uint64 `json:"evictions"`
	Expirations uint64 `json:"expirations"`
	Corruptions uint64 `json:"corruptions"`
}

var (
	clientCacheMu        sync.Mutex
	clientCacheHits      atomic.Uint64
	clientCacheMisses    atomic.Uint64
	clientCacheEvictions atomic.Uint64
	clientCacheExpired   atomic.Uint64
	clientCacheCorrupt   atomic.Uint64
)

// GetClientCacheStats returns process-wide client cache counters (#1466).
func GetClientCacheStats() ClientCacheStats {
	return ClientCacheStats{
		Hits: clientCacheHits.Load(), Misses: clientCacheMisses.Load(),
		Evictions: clientCacheEvictions.Load(), Expirations: clientCacheExpired.Load(),
		Corruptions: clientCacheCorrupt.Load(),
	}
}

func clientCacheDir(cfg common.Configuration) (string, error) {
	if cfg.ClientCache.Dir != "" {
		return cfg.ClientCache.Dir, nil
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "momo"), nil
}

// clientCacheKey scopes entries by client identity (tenant) and immutable
// object identity (wire name + content hash). It never crosses tenant scope.
func clientCacheKey(cfg common.Configuration, encryptedName, contentHash string) string {
	h := sha256.New()
	h.Write([]byte(cfg.Global.EncryptionTenant))
	h.Write([]byte{0})
	h.Write([]byte(encryptedName))
	h.Write([]byte{0})
	h.Write([]byte(contentHash))
	return hex.EncodeToString(h.Sum(nil))
}

func clientCacheEligible(cfg common.Configuration, contentHash string) bool {
	if !cfg.ClientCache.Enabled || cfg.Global.OPRFEnabled {
		return false
	}
	if len(contentHash) != 64 {
		return false
	}
	if _, err := hex.DecodeString(contentHash); err != nil {
		return false
	}
	return true
}

func clientCachePath(cfg common.Configuration, encryptedName, contentHash string) (string, error) {
	dir, err := clientCacheDir(cfg)
	if err != nil {
		return "", err
	}
	sub := filepath.Join(dir, "blobs")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		return "", err
	}
	return filepath.Join(sub, clientCacheKey(cfg, encryptedName, contentHash)+".bin"), nil
}

// clientCacheLookup validates a cached raw wire payload against the content
// hash. Stale, corrupt, or oversized entries are removed and treated as misses.
func clientCacheLookup(cfg common.Configuration, encryptedName, contentHash string) ([]byte, bool) {
	if !clientCacheEligible(cfg, contentHash) {
		return nil, false
	}
	path, err := clientCachePath(cfg, encryptedName, contentHash)
	if err != nil {
		clientCacheMisses.Add(1)
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		clientCacheMisses.Add(1)
		return nil, false
	}
	if int64(len(data)) > cfg.ClientCache.MaxBytes || len(data) == 0 {
		_ = os.Remove(path)
		clientCacheCorrupt.Add(1)
		clientCacheMisses.Add(1)
		return nil, false
	}
	if info, statErr := os.Stat(path); statErr == nil {
		ttl := time.Duration(cfg.ClientCache.TTLSeconds) * time.Second
		if time.Since(info.ModTime()) > ttl {
			_ = os.Remove(path)
			clientCacheExpired.Add(1)
			clientCacheMisses.Add(1)
			return nil, false
		}
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != contentHash {
		_ = os.Remove(path)
		clientCacheCorrupt.Add(1)
		clientCacheMisses.Add(1)
		return nil, false
	}
	clientCacheHits.Add(1)
	return data, true
}

func clientCacheRemove(cfg common.Configuration, encryptedName, contentHash string) {
	if path, err := clientCachePath(cfg, encryptedName, contentHash); err == nil {
		_ = os.Remove(path)
	}
}

// clientCacheStore writes a verified raw wire payload atomically and evicts
// oldest entries until the configured byte budget holds.
func clientCacheStore(cfg common.Configuration, encryptedName, contentHash string, data []byte) {
	if !clientCacheEligible(cfg, contentHash) || int64(len(data)) > cfg.ClientCache.MaxBytes || len(data) == 0 {
		return
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != contentHash {
		return
	}
	clientCacheMu.Lock()
	defer clientCacheMu.Unlock()
	path, err := clientCachePath(cfg, encryptedName, contentHash)
	if err != nil {
		return
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".cache-*.tmp")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return
	}
	_ = tmp.Chmod(0o600)
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return
	}
	clientCacheEvictLocked(dir, cfg.ClientCache.MaxBytes, path)
}

func clientCacheEvictLocked(dir string, maxBytes int64, keep string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type fileInfo struct {
		path string
		size int64
		mod  time.Time
	}
	var files []fileInfo
	var total int64
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".bin") {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		p := filepath.Join(dir, e.Name())
		files = append(files, fileInfo{path: p, size: info.Size(), mod: info.ModTime()})
		total += info.Size()
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.Before(files[j].mod) })
	for _, f := range files {
		if total <= maxBytes {
			break
		}
		if f.path == keep {
			continue
		}
		if err := os.Remove(f.path); err == nil {
			total -= f.size
			clientCacheEvictions.Add(1)
		}
	}
}
