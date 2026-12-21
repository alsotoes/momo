package storage

import (
	"bytes"
	"errors"
	"syscall"
	"testing"
	"time"
)

func TestScrubDepthShallowVsDeep(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer func() { _ = s.Close() }()
	if err := s.SetScrubDepth("bogus"); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("bad depth err=%v", err)
	}
	body := []byte("scrub-me")
	if err := s.Put("x", "h1", int64(len(body)), "", bytes.NewReader(body)); err != nil {
		t.Fatalf("put: %v", err)
	}
	// Shallow leaves open path untouched: no hash verification.
	if err := s.SetScrubDepth("shallow"); err != nil {
		t.Fatalf("set shallow: %v", err)
	}
	_, _, err = s.scrubBlob("h1")
	if err != nil {
		t.Fatalf("shallow scrub: %v", err)
	}
	// Deep verifies hash (unchanged existing behavior).
	if err := s.SetScrubDepth("deep"); err != nil {
		t.Fatalf("set deep: %v", err)
	}
	_, _, err = s.scrubBlob("h1")
	if err != nil {
		t.Fatalf("deep scrub: %v", err)
	}
	// Missing blob is tolerated in both modes.
	if err := s.SetScrubDepth("shallow"); err != nil {
		t.Fatal(err)
	}
	if canceled, q, err := s.scrubBlob("missing"); err != nil || canceled || q {
		t.Fatalf("missing scrub canceled=%v q=%v err=%v", canceled, q, err)
	}
	_ = time.Now()
}
