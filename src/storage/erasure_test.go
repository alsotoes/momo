package storage

import (
	"bytes"
	"errors"
	"syscall"
	"testing"
)

func TestErasureEncodeReconstructToleratesLosses(t *testing.T) {
	body := []byte("erasure-coded-object-data-1234567890")
	shards, err := EncodeErasure(body, 4, 2)
	if err != nil || len(shards) != 6 {
		t.Fatalf("encode len=%d err=%v", len(shards), err)
	}
	// Lose two shards (one data, one parity).
	loss := make([][]byte, 6)
	copy(loss, shards)
	loss[0] = nil
	loss[5] = nil
	out, err := ReconstructErasure(loss, 4, 2)
	if err != nil {
		t.Fatalf("reconstruct: %v", err)
	}
	got := bytes.Join(out, nil)[:len(body)]
	if !bytes.Equal(got, body) {
		t.Fatalf("got=%q want %q", got, body)
	}
	// Below k shards refused.
	for i := 0; i < 3; i++ {
		loss[i] = nil
	}
	if _, err := ReconstructErasure(loss, 4, 2); err == nil || !errors.Is(err, syscall.EIO) {
		t.Fatalf("below-k err=%v", err)
	}
	// Validation.
	if _, err := EncodeErasure(body, 0, 2); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("bad k err=%v", err)
	}
	if _, err := EncodeErasure(body, 32, 1); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("too many shards err=%v", err)
	}
	if _, err := ReconstructErasure(shards, 4, 1); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("bad len err=%v", err)
	}
}
