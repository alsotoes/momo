package storage

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"syscall"
	"testing"

	"github.com/alsotoes/momo/src/common"
)

func quorumTestSource(content map[int]string, survivors []Peer) *readQuorumSource {
	return &readQuorumSource{content: content, survivors: survivors}
}

type readQuorumSource struct {
	survivors []Peer
	content   map[int]string
}

func (s *readQuorumSource) Survivors(string) ([]Peer, error) { return s.survivors, nil }
func (s *readQuorumSource) Fetch(hash string, p Peer) (io.ReadCloser, error) {
	v, ok := s.content[p.ID]
	if !ok {
		return nil, syscall.EHOSTUNREACH
	}
	return io.NopCloser(strings.NewReader(v)), nil
}
func (s *readQuorumSource) Restore(string, io.Reader) error { return nil }

func TestReadQuorumAnyQuorumAllPartialFailure(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer func() { _ = s.Close() }()
	payload := []byte("quorum-payload")
	h := common.HashBytes(payload)
	if err := s.Put("obj", h, int64(len(payload)), "", bytes.NewReader(payload)); err != nil {
		t.Fatalf("put: %v", err)
	}
	src := quorumTestSource(map[int]string{1: string(payload), 2: string(payload)}, []Peer{{ID: 1}, {ID: 2}})
	s.rebuildSource = src
	if err := s.SetReadQuorum("bogus"); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("invalid mode err=%v", err)
	}
	// any: local open only
	if err := s.SetReadQuorum("any"); err != nil {
		t.Fatalf("any: %v", err)
	}
	if _, err := s.openVerifiedBlob(h); err != nil {
		t.Fatalf("any open: %v", err)
	}
	// quorum: local + one survivor out of 3 -> 2/3 meets majority (2)
	if err := s.SetReadQuorum("quorum"); err != nil {
		t.Fatalf("quorum: %v", err)
	}
	src.content = map[int]string{1: string(payload)}
	if _, err := s.openVerifiedBlob(h); err != nil {
		t.Fatalf("quorum with one survivor: %v", err)
	}
	// quorum: no survivor reachable -> only local 1/3 -> EIO
	src.content = map[int]string{}
	if _, err := s.openVerifiedBlob(h); err == nil || !errors.Is(err, syscall.EIO) {
		t.Fatalf("quorum partial failure err=%v want EIO", err)
	}
}

func TestReadQuorumAllStaleAndSingleReplica(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer func() { _ = s.Close() }()
	payload := []byte("quorum-payload")
	h := common.HashBytes(payload)
	if err := s.Put("obj", h, int64(len(payload)), "", bytes.NewReader(payload)); err != nil {
		t.Fatalf("put: %v", err)
	}
	src := quorumTestSource(map[int]string{1: string(payload), 2: string(payload)}, []Peer{{ID: 1}, {ID: 2}})
	s.rebuildSource = src
	if err := s.SetReadQuorum("all"); err != nil {
		t.Fatalf("all: %v", err)
	}
	if _, err := s.openVerifiedBlob(h); err != nil {
		t.Fatalf("all open: %v", err)
	}
	// all: one stale/corrupt survivor -> EIO
	src.content = map[int]string{1: string(payload), 2: "stale"}
	if _, err := s.openVerifiedBlob(h); err == nil || !errors.Is(err, syscall.EIO) {
		t.Fatalf("all stale survivor err=%v want EIO", err)
	}
	// no source: single replica satisfies all (total=1)
	s.rebuildSource = nil
	if _, err := s.openVerifiedBlob(h); err != nil {
		t.Fatalf("all single replica: %v", err)
	}
}
