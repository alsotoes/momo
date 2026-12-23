package transport

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"github.com/alsotoes/momo/src/common"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// multipartSpillPrefix names the per-upload spill directories created for
// multipart parts (issue #1358).
const multipartSpillPrefix = "momo-s3-multipart-"

// multipartSpillMarker names the file written into every spill directory this
// process creates. The sweep only removes directories carrying it, so a
// look-alike directory in a shared temp location is never deleted (it may belong
// to another user or another program).
const multipartSpillMarker = ".momo-multipart-spill"

// multipartSpillRootOverride is the operator-owned directory the daemon sets at
// startup (its data dir). Parts never live in a shared temp directory, so
// nothing outside this process can write where the sweep deletes.
var multipartSpillRootOverride struct {
	mu  sync.RWMutex
	dir string
}

// multipartLifecycleResolver maps a (bucket, key) to the enabled
// AbortIncompleteMultipartUpload threshold in days from the bucket's S3
// lifecycle rules (#1639). Nil means no per-bucket rules apply.
var multipartLifecycleResolver struct {
	mu sync.RWMutex
	fn func(bucket, key string) (days int, ok bool)
}

// SetMultipartLifecycleResolver installs the per-bucket AbortIncompleteMultipartUpload
// lookup used by the reaper. Nil clears it.
func SetMultipartLifecycleResolver(fn func(bucket, key string) (days int, ok bool)) {
	multipartLifecycleResolver.mu.Lock()
	multipartLifecycleResolver.fn = fn
	multipartLifecycleResolver.mu.Unlock()
}

// multipartAbortDaysFor consults the installed resolver, if any.
func multipartAbortDaysFor(bucket, key string) (int, bool) {
	multipartLifecycleResolver.mu.RLock()
	fn := multipartLifecycleResolver.fn
	multipartLifecycleResolver.mu.RUnlock()
	if fn == nil {
		return 0, false
	}
	return fn(bucket, key)
}

// SetMultipartSpillRoot places multipart parts below dir. The daemon calls this
// with its data directory; without it the spill falls back to a private
// per-user cache directory.
func SetMultipartSpillRoot(dir string) {
	multipartSpillRootOverride.mu.Lock()
	multipartSpillRootOverride.dir = dir
	multipartSpillRootOverride.mu.Unlock()
}

// configuredSpillRoot returns the override, or a private per-user cache path.
func configuredSpillRoot() (string, error) {
	multipartSpillRootOverride.mu.RLock()
	dir := multipartSpillRootOverride.dir
	multipartSpillRootOverride.mu.RUnlock()
	if dir != "" {
		return filepath.Join(dir, "multipart-spill"), nil
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "momo", "multipart-spill"), nil
}

// multipartSpillRoot returns this daemon's private spill root (0700), creating it
// on first use.
func multipartSpillRoot() (string, error) {
	root, cerr := configuredSpillRoot()
	if cerr != nil {
		return "", cerr
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	info, err := os.Lstat(root)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("spill root %s is not a private directory: %w", root, syscall.EPERM)
	}
	return root, nil
}

// createMultipartSpillDir makes a private (0700) spill directory under the
// private root and stamps it with the ownership marker. The name is random, so it
// cannot be predicted by another process.
func createMultipartSpillDir() (string, error) {
	root, err := multipartSpillRoot()
	if err != nil {
		return "", err
	}
	var nonce [12]byte
	if _, rerr := rand.Read(nonce[:]); rerr != nil {
		return "", rerr
	}
	dir := filepath.Join(root, hex.EncodeToString(nonce[:]))
	if merr := os.Mkdir(dir, 0o700); merr != nil {
		return "", merr
	}
	if werr := os.WriteFile(filepath.Join(dir, multipartSpillMarker), nil, 0o600); werr != nil {
		_ = os.RemoveAll(dir)
		return "", werr
	}
	return dir, nil
}

// Multipart reaping cadence. The TTL is the policy; the sweep runs at half of
// it so expired parts are not left far past their deadline, clamped to
// [1m, 10m] to bound sweep cost (#1423).
const (
	multipartReapMinInterval = time.Minute
	multipartReapMaxInterval = 10 * time.Minute
)

// multipartReapIntervalFor returns the sweep cadence for an upload TTL.
func multipartReapIntervalFor(ttl time.Duration) time.Duration {
	d := ttl / 2
	if d < multipartReapMinInterval {
		return multipartReapMinInterval
	}
	if d > multipartReapMaxInterval {
		return multipartReapMaxInterval
	}
	return d
}

// ReapExpiredMultipartUploads drops incomplete multipart sessions older than ttl
// along with their spooled parts, and removes spill directories left behind by a
// daemon that died mid-upload. Returns how many sessions and directories were
// removed. A ttl <= 0 disables reaping entirely. A matching enabled bucket
// lifecycle AbortIncompleteMultipartUpload rule expires an upload earlier than
// the global ttl; the earliest applicable deadline wins (#1639).
func ReapExpiredMultipartUploads(ttl time.Duration, now time.Time, tempRoot string) (sessions, orphans int) {
	if ttl <= 0 {
		return 0, 0
	}
	cutoff := now.Add(-ttl)

	muUploads.Lock()
	for id, up := range uploads {
		uploadCutoff := cutoff
		if days, ok := multipartAbortDaysFor(up.bucket, up.key); ok && days > 0 {
			if ruleCutoff := now.Add(-time.Duration(days) * 24 * time.Hour); ruleCutoff.After(uploadCutoff) {
				uploadCutoff = ruleCutoff
			}
		}
		if up.createdAt.After(uploadCutoff) {
			continue
		}
		up.mu.Lock()
		dir := up.spillDir
		up.mu.Unlock()
		delete(uploads, id)
		removeSpill(dir)
		sessions++
		log.Printf("AUDIT: multipart upload %s expired after %s (bucket=%s key=%s)", common.SanitizeLog(id), now.Sub(uploadCutoff).Round(time.Second), common.SanitizeLog(up.bucket), common.SanitizeLog(up.key))
	}
	muUploads.Unlock()

	if tempRoot == "" {
		root, rerr := multipartSpillRoot()
		if rerr != nil {
			log.Printf("AUDIT: multipart spill root unavailable: %v", rerr)
			return sessions, 0
		}
		tempRoot = root
	}

	entries, err := os.ReadDir(tempRoot)
	if err != nil {
		log.Printf("AUDIT: multipart spill scan of %s failed: %v", tempRoot, err)
		return sessions, 0
	}
	paths := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), multipartSpillPrefix) {
			paths = append(paths, filepath.Join(tempRoot, e.Name()))
		}
	}
	return sessions, removeOrphanSpills(paths, cutoff)
}

// removeOrphanSpills deletes spill directories that are not referenced by a live
// session and whose modification time is older than cutoff. A directory that a
// live session still owns is left alone so an in-flight upload is never
// destroyed.
func removeOrphanSpills(paths []string, cutoff time.Time) int {
	muUploads.Lock()
	live := make(map[string]struct{}, len(uploads))
	for _, up := range uploads {
		up.mu.Lock()
		if up.spillDir != "" {
			live[up.spillDir] = struct{}{}
		}
		up.mu.Unlock()
	}
	muUploads.Unlock()

	removed := 0
	for _, p := range paths {
		if _, ok := live[p]; ok {
			continue
		}
		info, err := os.Lstat(p)
		if err != nil || !info.IsDir() || info.ModTime().After(cutoff) {
			continue
		}
		// Ownership proof: only directories this process stamped are ours to
		// delete. Anything else in a shared temp root is left alone.
		if _, mErr := os.Lstat(filepath.Join(p, multipartSpillMarker)); mErr != nil {
			continue
		}
		removeSpill(p)
		removed++
	}
	if removed > 0 {
		log.Printf("AUDIT: removed %d orphaned multipart spill director(ies)", removed)
	}
	return removed
}

// StartMultipartReaper runs the expiry sweep at startup and then periodically
// until ctx is cancelled. It returns a channel closed when the loop has exited,
// so shutdown (and tests) can wait for a clean stop.
func StartMultipartReaper(ctx context.Context, ttl time.Duration) <-chan struct{} {
	done := make(chan struct{})
	if ttl <= 0 {
		close(done)
		return done
	}
	go func() {
		defer close(done)
		defer func() {
			if r := recover(); r != nil {
				log.Printf("AUDIT: multipart reaper panicked: %v", r)
			}
		}()

		// Issue #1371: rebuild sessions from the manifests a previous process left
		// behind, before the first sweep can consider them orphans.
		RecoverMultipartSessions(ttl, time.Now())

		sessions, orphans := ReapExpiredMultipartUploads(ttl, time.Now(), "")
		if sessions+orphans > 0 {
			log.Printf("AUDIT: multipart reaper start: %d session(s), %d orphan(s)", sessions, orphans)
		}

		ticker := time.NewTicker(multipartReapIntervalFor(ttl))
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				ReapExpiredMultipartUploads(ttl, time.Now(), "")
			}
		}
	}()
	return done
}

// MultipartTTLFromConfig parses the configured TTL, falling back to the default
// when the value is unusable (the loader rejects bad values, so this is a
// belt-and-braces path for programmatic configuration).
func MultipartTTLFromConfig(raw string) time.Duration {
	if raw == "" {
		return 24 * time.Hour
	}
	ttl, err := time.ParseDuration(raw)
	if err != nil {
		log.Printf("AUDIT: invalid multipart_upload_ttl %q; using 24h: %v", raw, err)
		return 24 * time.Hour
	}
	return ttl
}

// MultipartStats reports the open multipart uploads on this node and the bytes
// their spooled parts currently hold. It reads the session map only, so a scrape
// never walks the spill directory.
func MultipartStats() (uploadsCount int, spillBytes int64) {
	muUploads.Lock()
	defer muUploads.Unlock()
	for _, up := range uploads {
		up.mu.Lock()
		uploadsCount++
		for _, p := range up.parts {
			spillBytes += p.size
		}
		up.mu.Unlock()
	}
	return uploadsCount, spillBytes
}
