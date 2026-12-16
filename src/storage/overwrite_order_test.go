package storage

import (
	"bytes"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/alsotoes/momo/src/common"
)

func TestPutWithTimestampIgnoresStaleOverwrite(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewCASStore: %v", err)
	}
	defer func() { _ = s.Close() }()

	first := []byte("newer")
	firstHash := common.HashBytes(first)
	if applied, err := s.PutWithTimestamp("obj", firstHash, int64(len(first)), "", bytes.NewReader(first), 200); err != nil || !applied {
		t.Fatalf("newer put: applied=%v err=%v", applied, err)
	}

	stale := []byte("older")
	staleHash := common.HashBytes(stale)
	if applied, err := s.PutWithTimestamp("obj", staleHash, int64(len(stale)), "", bytes.NewReader(stale), 100); err != nil || applied {
		t.Fatalf("stale put: applied=%v err=%v", applied, err)
	}

	meta, err := s.GetMeta("obj")
	if err != nil {
		t.Fatalf("GetMeta: %v", err)
	}
	if meta.Hash != firstHash || meta.Size != int64(len(first)) || meta.ModTime != 200 {
		t.Fatalf("stale write changed metadata: %+v", meta)
	}
	rc, _, err := s.Get("obj")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	data, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(data) != string(first) {
		t.Fatalf("stale write changed content: %q", data)
	}
	if ok, err := s.Has(staleHash); err != nil || ok {
		t.Fatalf("stale blob should not be stored: ok=%v err=%v", ok, err)
	}
}

func TestPutWithTimestampAppliesNewerOverwrite(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewCASStore: %v", err)
	}
	defer func() { _ = s.Close() }()

	old := []byte("old")
	oldHash := common.HashBytes(old)
	if applied, err := s.PutWithTimestamp("obj", oldHash, int64(len(old)), "", bytes.NewReader(old), 100); err != nil || !applied {
		t.Fatalf("old put: applied=%v err=%v", applied, err)
	}
	newer := []byte("newer")
	newerHash := common.HashBytes(newer)
	if applied, err := s.PutWithTimestamp("obj", newerHash, int64(len(newer)), "", bytes.NewReader(newer), 200); err != nil || !applied {
		t.Fatalf("newer put: applied=%v err=%v", applied, err)
	}
	meta, err := s.GetMeta("obj")
	if err != nil {
		t.Fatalf("GetMeta: %v", err)
	}
	if meta.Hash != newerHash || meta.ModTime != 200 {
		t.Fatalf("newer write not applied: %+v", meta)
	}
}

func TestPutWithTimestampZeroKeepsLegacyOverwrite(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewCASStore: %v", err)
	}
	defer func() { _ = s.Close() }()

	first := []byte("first")
	firstHash := common.HashBytes(first)
	if applied, err := s.PutWithTimestamp("obj", firstHash, int64(len(first)), "", bytes.NewReader(first), 500); err != nil || !applied {
		t.Fatalf("first put: applied=%v err=%v", applied, err)
	}
	legacy := []byte("legacy")
	legacyHash := common.HashBytes(legacy)
	if err := s.Put("obj", legacyHash, int64(len(legacy)), "", bytes.NewReader(legacy)); err != nil {
		t.Fatalf("legacy put: %v", err)
	}
	meta, err := s.GetMeta("obj")
	if err != nil {
		t.Fatalf("GetMeta: %v", err)
	}
	if meta.Hash != legacyHash || meta.ModTime <= 0 || meta.ModTime == 500 {
		t.Fatalf("legacy put must overwrite with wall-clock timestamp: %+v", meta)
	}
}

func TestPutWithTimestampDrainsStaleContent(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewCASStore: %v", err)
	}
	defer func() { _ = s.Close() }()

	first := []byte("newer")
	firstHash := common.HashBytes(first)
	if applied, err := s.PutWithTimestamp("obj", firstHash, int64(len(first)), "", bytes.NewReader(first), 200); err != nil || !applied {
		t.Fatalf("newer put: applied=%v err=%v", applied, err)
	}
	stale := strings.NewReader("older-payload")
	staleHash := common.HashBytes([]byte("older-payload"))
	if applied, err := s.PutWithTimestamp("obj", staleHash, 13, "", stale, 100); err != nil || applied {
		t.Fatalf("stale put: applied=%v err=%v", applied, err)
	}
	if stale.Len() != 0 {
		t.Fatalf("stale content not drained: remaining %d bytes", stale.Len())
	}
}

func TestPutWithTimestampConcurrentFinalOrder(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewCASStore: %v", err)
	}
	defer func() { _ = s.Close() }()

	older := []byte("older")
	newer := []byte("newer")
	olderHash := common.HashBytes(older)
	newerHash := common.HashBytes(newer)

	for i := 0; i < 20; i++ {
		name := "race-" + string(rune('a'+i))
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _ = s.PutWithTimestamp(name, olderHash, int64(len(older)), "", bytes.NewReader(older), 100)
		}()
		go func() {
			defer wg.Done()
			_, _ = s.PutWithTimestamp(name, newerHash, int64(len(newer)), "", bytes.NewReader(newer), 200)
		}()
		wg.Wait()
		meta, err := s.GetMeta(name)
		if err != nil {
			t.Fatalf("GetMeta %s: %v", name, err)
		}
		if meta.Hash != newerHash || meta.ModTime != 200 {
			t.Fatalf("iter %d final order wrong: %+v", i, meta)
		}
	}
}
