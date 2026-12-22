package storage

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"testing"
)

var perfSizes = []struct {
	name string
	size int
}{
	{"1MiB", 1 << 20},
	{"64MiB", 64 << 20},
	{"256MiB", 256 << 20},
}

func newBenchPayload(size int) []byte {
	data := make([]byte, size)
	for i := 0; i < size && i < len(data); i++ {
		data[i] = byte(i * 31)
	}
	return data
}

func benchPayloadHash(data []byte) string {
	sum := sha256.Sum256(data)
	var hexBuf [sha256.Size * 2]byte
	hex.Encode(hexBuf[:], sum[:])
	return string(hexBuf[:])
}

// BenchmarkLocalWrite measures the 64KB-buffered local blobstore write path
// (os.TempDir-backed). A unique hash per iteration forces a fresh path write.
func BenchmarkLocalWrite(b *testing.B) {
	for _, sz := range perfSizes {
		b.Run(sz.name, func(b *testing.B) {
			store, err := NewLocalBlobStore(b.TempDir())
			if err != nil {
				b.Fatal(err)
			}
			defer store.Close()
			payload := newBenchPayload(sz.size)
			b.SetBytes(int64(sz.size))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				hash := fmt.Sprintf("%064x", i)
				if err := store.PutBlob(hash, bytes.NewReader(payload)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkReadVerify measures the cost of verify-on-read over a full
// in-memory blob: streaming the bytes through the storing hasher and
// asserting the content-address (the current per-read SHA-256 cost).
func BenchmarkReadVerify(b *testing.B) {
	for _, sz := range perfSizes {
		b.Run(sz.name, func(b *testing.B) {
			payload := newBenchPayload(sz.size)
			expected := benchPayloadHash(payload)
			b.SetBytes(int64(sz.size))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				v := newVerifyingReader(bytes.NewReader(payload), expected)
				if _, err := io.Copy(io.Discard, v); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkTrustedRead measures the cost of reading an ALREADY-TRUSTED blob
// through the verifiedCache policy: the first read (outside the timer)
// establishes trust with a full SHA-256, then every timed iteration is a plain
// io.Copy with no re-hashing. It should move toward raw copy/disk-read cost
// versus the cold BenchmarkReadVerify path (Win1, #950 / RV-T12).
func BenchmarkTrustedRead(b *testing.B) {
	for _, sz := range perfSizes {
		b.Run(sz.name, func(b *testing.B) {
			payload := newBenchPayload(sz.size)
			blobs, err := NewLocalBlobStore(b.TempDir())
			if err != nil {
				b.Fatal(err)
			}
			defer blobs.Close()
			hash := benchPayloadHash(payload)
			if err := blobs.PutBlob(hash, bytes.NewReader(payload)); err != nil {
				b.Fatal(err)
			}
			vc := newVerifiedCache()
			// Establish trust once (full verify, outside the timed region).
			vr := vc.Verify(io.NopCloser(bytes.NewReader(payload)), hash)
			if _, err := io.Copy(io.Discard, vr); err != nil {
				b.Fatal(err)
			}
			b.SetBytes(int64(sz.size))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				f, err := blobs.GetBlob(hash)
				if err != nil {
					b.Fatal(err)
				}
				r := vc.Verify(f, hash)
				if _, err := io.Copy(io.Discard, r); err != nil {
					b.Fatal(err)
				}
				if err := r.Close(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkS3PutSpool measures the S3 spool+hash single pass
// (os.CreateTemp + io.MultiWriter(spill, hasher) over a size-bounded
// reader), excluding the HTTP round trip.
func BenchmarkS3PutSpool(b *testing.B) {
	for _, sz := range perfSizes {
		b.Run(sz.name, func(b *testing.B) {
			payload := newBenchPayload(sz.size)
			b.SetBytes(int64(sz.size))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				spill, err := os.CreateTemp("", "momo-s3-put-*")
				if err != nil {
					b.Fatal(err)
				}
				hasher := sha256.New()
				if _, err := io.Copy(io.MultiWriter(spill, hasher), bytes.NewReader(payload)); err != nil {
					_ = spill.Close()
					b.Fatal(err)
				}
				_ = spill.Close()
				_ = os.Remove(spill.Name())
			}
		})
	}
}

// BenchmarkLocalWriteSmall measures the per-Put buffered-writer allocation cost
// for small objects (4 KiB), where the fixed 64 KiB buffer dominates.
func BenchmarkLocalWriteSmall(b *testing.B) {
	dir := b.TempDir()
	bs, err := NewLocalBlobStore(dir)
	if err != nil {
		b.Fatalf("NewLocalBlobStore: %v", err)
	}
	defer func() { _ = bs.Close() }()
	bs.SetSyncEnabled(false) // isolate buffered-write allocation from fsync latency
	data := make([]byte, 4096)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := bs.PutBlob(fmt.Sprintf("tiny-%d", i), bytes.NewReader(data)); err != nil {
			b.Fatalf("PutBlob: %v", err)
		}
	}
}
