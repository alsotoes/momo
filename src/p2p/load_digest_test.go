package p2p

import (
	"testing"
)

func TestLoadDigestRoundTripAndTruncation(t *testing.T) {
	in := &PeerLoad{
		DiskUsedPercent: 42, InflightRequests: 7, ReplicationQueue: 2, UpdatedUnixNano: 99,
		ModeDigestCount: 2,
		ModeDigest: [maxModeDigestEntries]ModeDigest{
			{Mode: 1, LatencyNs: 1000, Throughput: 2.5, SuccessRate: 0.75, ErrorRate: 0.25, Samples: 12},
			{Mode: 2, LatencyNs: 500, Throughput: 1.5, SuccessRate: 1, ErrorRate: 0, Samples: 4},
		},
	}
	out, err := DecodeLoadPayload(in.Encode())
	if err != nil {
		t.Fatalf("DecodeLoadPayload: %v", err)
	}
	if out.ModeDigestCount != 2 || out.ModeDigest[0] != in.ModeDigest[0] || out.ModeDigest[1] != in.ModeDigest[1] {
		t.Fatalf("digest mismatch: count=%d entries=%+v", out.ModeDigestCount, out.ModeDigest)
	}
	if out.DiskUsedPercent != 42 || out.UpdatedUnixNano != 99 {
		t.Fatalf("base fields mismatch: %+v", out)
	}

	many := &PeerLoad{ModeDigestCount: 12}
	for i := range many.ModeDigest {
		many.ModeDigest[i].Mode = i
	}
	truncated, err := DecodeLoadPayload(many.Encode())
	if err != nil {
		t.Fatalf("decode truncated: %v", err)
	}
	if truncated.ModeDigestCount != maxModeDigestEntries {
		t.Fatalf("expected %d entries, got %d", maxModeDigestEntries, truncated.ModeDigestCount)
	}

	bad := in.Encode()
	bad[loadPayloadSize] = 9
	if _, err := DecodeLoadPayload(bad); err == nil {
		t.Fatal("expected count out of range error")
	}
	short := append(in.Encode(), 0)
	if _, err := DecodeLoadPayload(short); err == nil {
		t.Fatal("expected length mismatch error")
	}
}
