package p2p

import (
	"errors"
	"syscall"
	"testing"
)

func TestMetadataReadConsistencyQuorum(t *testing.T) {
	m := &MetadataRPCProvider{}
	if err := m.SetReadConsistency("bogus"); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("invalid setter err=%v", err)
	}
	// Default/any accepts one responder.
	if err := m.SetReadConsistency("any"); err != nil {
		t.Fatalf("any: %v", err)
	}
	if err := m.checkReadQuorum(3, 1); err != nil {
		t.Fatalf("any shortfall: %v", err)
	}
	if err := m.SetReadConsistency("quorum"); err != nil {
		t.Fatalf("quorum: %v", err)
	}
	if err := m.checkReadQuorum(3, 2); err != nil {
		t.Fatalf("quorum met: %v", err)
	}
	if err := m.checkReadQuorum(3, 1); err == nil || !errors.Is(err, syscall.EIO) {
		t.Fatalf("quorum shortfall err=%v want EIO", err)
	}
	if err := m.SetReadConsistency("all"); err != nil {
		t.Fatalf("all: %v", err)
	}
	if err := m.checkReadQuorum(3, 3); err != nil {
		t.Fatalf("all met: %v", err)
	}
	if err := m.checkReadQuorum(3, 2); err == nil || !errors.Is(err, syscall.EIO) {
		t.Fatalf("all shortfall err=%v want EIO", err)
	}
}
