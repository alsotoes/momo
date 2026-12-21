package storage

import (
	"bytes"
	"errors"
	"syscall"
	"testing"

	"crypto/sha256"
	"encoding/hex"

	"github.com/alsotoes/momo/src/common"
)

func TestTenantArchiveExportVerifyErase(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer func() { _ = s.Close() }()
	h1 := hashHex("one")
	h2 := hashHex("two")
	if err := s.Put("t1/a", h1, 3, "", bytes.NewReader([]byte("one"))); err != nil {
		t.Fatalf("put a: %v", err)
	}
	if err := s.Put("t1/b", h2, 3, "", bytes.NewReader([]byte("two"))); err != nil {
		t.Fatalf("put b: %v", err)
	}
	data, err := s.ExportTenantArchive("t1")
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	arch, err := VerifyTenantArchive(data)
	if err != nil || len(arch.Objects) != 2 || arch.TenantID != "t1" {
		t.Fatalf("verify arch=%+v err=%v", arch, err)
	}
	bad := bytes.Replace(data, []byte("b25l"), []byte("dHdv"), 1)
	if _, err := VerifyTenantArchive(bad); err == nil {
		t.Fatal("tampered archive must fail verification")
	}
	if err := s.PutTenantConfig(&common.TenantConfig{ID: "t1", MasterKeyID: "k"}); err != nil {
		t.Fatalf("tenant cfg: %v", err)
	}
	deleted, err := s.EraseTenant("t1")
	if err != nil || deleted != 2 {
		t.Fatalf("erase=%d err=%v", deleted, err)
	}
	if err := s.VerifyTenantErased("t1"); err != nil {
		t.Fatalf("verify erased: %v", err)
	}
}

func hashHex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestTenantArchiveValidation(t *testing.T) {
	s, _ := NewCASStore(t.TempDir())
	defer func() { _ = s.Close() }()
	if _, err := s.ExportTenantArchive(""); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("bad export err=%v", err)
	}
	if _, err := s.ExportTenantArchive("a/b"); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("slash export err=%v", err)
	}
	if _, err := s.EraseTenant(""); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("bad erase err=%v", err)
	}
	if err := s.VerifyTenantErased(""); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("bad verify err=%v", err)
	}
}

func TestTenantArchiveResidualAndMalformed(t *testing.T) {
	s, _ := NewCASStore(t.TempDir())
	defer func() { _ = s.Close() }()
	if _, err := VerifyTenantArchive([]byte("not-json")); err == nil {
		t.Fatal("malformed archive must fail")
	}
	if _, err := VerifyTenantArchive([]byte(`{"version":2,"tenant_id":"t"}`)); err == nil {
		t.Fatal("unsupported version must fail")
	}
	if err := s.Put("t2/x", hashHex("x"), 1, "", bytes.NewReader([]byte("x"))); err != nil {
		t.Fatalf("put: %v", err)
	}
	if err := s.VerifyTenantErased("t2"); err == nil || !errors.Is(err, syscall.EBUSY) {
		t.Fatalf("residual objects err=%v", err)
	}
	if err := s.PutTenantConfig(&common.TenantConfig{ID: "t3", MasterKeyID: "k"}); err != nil {
		t.Fatalf("cfg: %v", err)
	}
	if err := s.VerifyTenantErased("t3"); err == nil || !errors.Is(err, syscall.EBUSY) {
		t.Fatalf("residual config err=%v", err)
	}
}
