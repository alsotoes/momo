package storage

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/alsotoes/momo/src/common"
)

type redirectTestSource struct {
	peer     Peer
	content  string
	fetchErr error
	targetOK bool
	reported []bool
}

func (s *redirectTestSource) Survivors(string) ([]Peer, error) { return []Peer{s.peer}, nil }
func (s *redirectTestSource) Fetch(hash string, p Peer) (io.ReadCloser, error) {
	if s.fetchErr != nil {
		return nil, s.fetchErr
	}
	return io.NopCloser(strings.NewReader(s.content)), nil
}
func (s *redirectTestSource) Restore(string, io.Reader) error { return nil }
func (s *redirectTestSource) RedirectTarget(string) (Peer, bool) {
	return s.peer, s.targetOK
}
func (s *redirectTestSource) ReportRedirect(_ Peer, ok bool) {
	s.reported = append(s.reported, ok)
}

func TestOpenVerifiedBlobRedirectsAndReportsSuccess(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer func() { _ = s.Close() }()
	payload := []byte("redirected-payload")
	hash := "redirect-hash"
	src := &redirectTestSource{peer: Peer{ID: 1}, content: string(payload), targetOK: true}
	s.rebuildSource = src
	s.degradedRead = true
	// No local copy: redirectedRead is attempted first and succeeds.
	rc, err := s.openVerifiedBlob(hash)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(got, payload) {
		t.Fatalf("got %q, want %q", got, payload)
	}
	if len(src.reported) != 1 || !src.reported[0] {
		t.Fatalf("expected success report, got %v", src.reported)
	}
}

func TestOpenVerifiedBlobFallsBackLocallyWhenRedirectFails(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer func() { _ = s.Close() }()
	payload := []byte("local-payload")
	// Store a valid local blob (Put computes its real content hash).
	realHash := common.HashBytes(payload)
	if err := s.Put("obj", realHash, int64(len(payload)), "", bytes.NewReader(payload)); err != nil {
		t.Fatalf("put: %v", err)
	}
	src := &redirectTestSource{peer: Peer{ID: 1}, fetchErr: errors.New("peer down"), targetOK: true}
	s.rebuildSource = src
	rc, err := s.openVerifiedBlob(realHash)
	if err != nil {
		t.Fatalf("local fallback failed: %v", err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(got, payload) {
		t.Fatalf("got %q, want local %q", got, payload)
	}
	if len(src.reported) != 1 || src.reported[0] {
		t.Fatalf("expected failure report, got %v", src.reported)
	}
}

func TestOpenVerifiedBlobNoRedirectKeepsLocal(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer func() { _ = s.Close() }()
	payload := []byte("plain-local")
	h := common.HashBytes(payload)
	if err := s.Put("obj", h, int64(len(payload)), "", bytes.NewReader(payload)); err != nil {
		t.Fatalf("put: %v", err)
	}
	src := &redirectTestSource{peer: Peer{ID: 1}, content: "wrong", targetOK: false}
	s.rebuildSource = src
	rc, err := s.openVerifiedBlob(h)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(got, payload) {
		t.Fatalf("unexpected local bytes")
	}
	if len(src.reported) != 0 {
		t.Fatalf("no redirect report expected")
	}
}
