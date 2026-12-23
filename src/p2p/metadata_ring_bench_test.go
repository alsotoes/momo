package p2p

import (
	"hash/crc32"
	"testing"
)

// Benchmarks for #1635 B3 (integer-only metadata hash ring): Lookup must not
// allocate; Replicas allocates only the result slice and a small seen set.
func BenchmarkMetadataRingLookup(b *testing.B) {
	r := NewRing([]int32{0, 1, 2, 3, 4}, 3)
	key := "tenant/object-1234567890"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = r.Lookup(key)
	}
}

func BenchmarkMetadataRingReplicas(b *testing.B) {
	r := NewRing([]int32{0, 1, 2, 3, 4}, 3)
	key := "tenant/object-1234567890"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = r.Replicas(key, 3)
	}
}

// TestCRC32KeyMatchesStdlib pins the zero-allocation CRC helper to the stdlib
// CRC32C result for the same keys (#1635 B3).
func TestCRC32KeyMatchesStdlib(t *testing.T) {
	for _, key := range []string{"", "a", "tenant/object", "metadata/shard-0", "longer-key-with-many-bytes-0123456789"} {
		want := crc32.Checksum([]byte(key), crc32Table)
		if got := crc32Key(key); got != want {
			t.Fatalf("crc32Key(%q) = %#x, want %#x", key, got, want)
		}
	}
}
