package storage

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"syscall"
	"testing"

	"go.uber.org/goleak"
)

func tkey(c byte) string { return strings.Repeat(string([]byte{c}), 64) }

func TestTenantEncryptionPerTenantAndCrossTenantDenial(t *testing.T) {
	defer goleak.VerifyNone(t)
	inner, err := NewLocalBlobStore(t.TempDir())
	if err != nil {
		t.Fatalf("local: %v", err)
	}
	s, err := NewTenantEncryptedBlobStore(inner, tkey('a'), map[string]string{"tenant-a": tkey('b'), "tenant-b": tkey('c')})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if err := s.PutBlobForTenant("tenant-a", "h1", bytes.NewReader([]byte("secret-a"))); err != nil {
		t.Fatalf("put a: %v", err)
	}
	rc, err := s.GetBlobForTenant("tenant-a", "h1")
	if err != nil {
		t.Fatalf("get a: %v", err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(got) != "secret-a" {
		t.Fatalf("got %q", got)
	}
	// Cross-tenant read: tenant-b has its own key/namespace; must not see tenant-a.
	if _, err := s.GetBlobForTenant("tenant-b", "h1"); err == nil {
		t.Fatal("cross-tenant read must fail")
	}
	// Missing tenant key fails closed.
	if err := s.PutBlobForTenant("unknown", "h2", bytes.NewReader([]byte("x"))); err == nil || !errors.Is(err, syscall.EACCES) {
		t.Fatalf("missing key put err=%v", err)
	}
	if _, err := s.GetBlobForTenant("unknown", "h1"); err == nil || !errors.Is(err, syscall.EACCES) {
		t.Fatalf("missing key get err=%v", err)
	}
	if err := s.DeleteBlobForTenant("tenant-a", "h1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := s.GetBlobForTenant("tenant-a", "h1"); err == nil {
		t.Fatal("deleted tenant blob must be missing")
	}
	_ = s.Close()
}

func TestTenantEncryptionConstructorValidation(t *testing.T) {
	inner, _ := NewLocalBlobStore(t.TempDir())
	cases := []struct {
		def  string
		keys map[string]string
		nilI bool
	}{
		{nilI: true}, {def: "bad"}, {keys: map[string]string{"": tkey('b')}},
	}
	for i, c := range cases {
		in := BlobStore(inner)
		if c.nilI {
			in = nil
		}
		if _, err := NewTenantEncryptedBlobStore(in, c.def, c.keys); err == nil || !errors.Is(err, syscall.EINVAL) {
			t.Errorf("case %d err=%v", i, err)
		}
	}
}

func TestTenantEncryptionLegacyFallbackAndRestart(t *testing.T) {
	defer goleak.VerifyNone(t)
	dir := t.TempDir()
	inner, err := NewLocalBlobStore(dir)
	if err != nil {
		t.Fatalf("local: %v", err)
	}
	s, err := NewTenantEncryptedBlobStore(inner, tkey('a'), map[string]string{"tenant-a": tkey('b')})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	// Legacy node-wide write/read.
	if err := s.PutBlob("legacy-h", bytes.NewReader([]byte("legacy-body"))); err != nil {
		t.Fatalf("legacy put: %v", err)
	}
	rc, err := s.GetBlobForTenant("tenant-a", "legacy-h")
	if err != nil {
		t.Fatalf("legacy fallback: %v", err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(got) != "legacy-body" {
		t.Fatalf("legacy got %q", got)
	}
	// Tenant blob survives restart.
	if err := s.PutBlobForTenant("tenant-a", "th", bytes.NewReader([]byte("tenant-body"))); err != nil {
		t.Fatalf("put tenant: %v", err)
	}
	_ = s.Close()
	inner2, err := NewLocalBlobStore(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	s2, err := NewTenantEncryptedBlobStore(inner2, tkey('a'), map[string]string{"tenant-a": tkey('b')})
	if err != nil {
		t.Fatalf("new2: %v", err)
	}
	defer func() { _ = s2.Close() }()
	rc, err = s2.GetBlobForTenant("tenant-a", "th")
	if err != nil {
		t.Fatalf("restart get: %v", err)
	}
	got, _ = io.ReadAll(rc)
	_ = rc.Close()
	if string(got) != "tenant-body" {
		t.Fatalf("restart got %q", got)
	}
}

func TestTenantEncryptionLegacyGetDeleteAndNoDefault(t *testing.T) {
	defer goleak.VerifyNone(t)
	inner, _ := NewLocalBlobStore(t.TempDir())
	s, _ := NewTenantEncryptedBlobStore(inner, tkey('a'), map[string]string{"t": tkey('b')})
	if err := s.PutBlob("lh", bytes.NewReader([]byte("legacy"))); err != nil {
		t.Fatalf("put: %v", err)
	}
	rc, err := s.GetBlob("lh")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	body, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(body) != "legacy" {
		t.Fatalf("body=%q", body)
	}
	if err := s.DeleteBlob("lh"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := s.GetBlob("lh"); err == nil {
		t.Fatal("deleted legacy blob readable")
	}
	// Store without legacy default key fails closed for legacy APIs.
	inner2, _ := NewLocalBlobStore(t.TempDir())
	s2, err := NewTenantEncryptedBlobStore(inner2, "", map[string]string{"t": tkey('b')})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if err := s2.PutBlob("h", bytes.NewReader([]byte("x"))); err == nil || !errors.Is(err, syscall.EACCES) {
		t.Fatalf("no-default put err=%v", err)
	}
	if _, err := s2.GetBlob("h"); err == nil || !errors.Is(err, syscall.EACCES) {
		t.Fatalf("no-default get err=%v", err)
	}
}

func TestTenantEncryptionRotationAndRetire(t *testing.T) {
	defer goleak.VerifyNone(t)
	inner, _ := NewLocalBlobStore(t.TempDir())
	s, err := NewTenantEncryptedBlobStore(inner, tkey('a'), map[string]string{"t": tkey('b')})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if err := s.PutBlobForTenant("t", "old", bytes.NewReader([]byte("old-body"))); err != nil {
		t.Fatalf("put old: %v", err)
	}
	if err := s.RotateTenantKey("t", "k2", tkey('c')); err != nil {
		t.Fatalf("rotate: %v", err)
	}
	rc, err := s.GetBlobForTenant("t", "old")
	if err != nil {
		t.Fatalf("read old after rotate: %v", err)
	}
	body, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(body) != "old-body" {
		t.Fatalf("old body=%q", body)
	}
	if err := s.PutBlobForTenant("t", "new", bytes.NewReader([]byte("new-body"))); err != nil {
		t.Fatalf("put new: %v", err)
	}
	if err := s.RetireTenantKey("t", ""); err != nil {
		t.Fatalf("retire old: %v", err)
	}
	if _, err := s.GetBlobForTenant("t", "old"); err == nil {
		t.Fatal("retired key must make old blob unreadable")
	}
	rc, err = s.GetBlobForTenant("t", "new")
	if err != nil {
		t.Fatalf("read new after retire: %v", err)
	}
	_, _ = io.Copy(io.Discard, rc)
	_ = rc.Close()
	if err := s.RetireTenantKey("t", "k2"); err != nil {
		t.Fatalf("retire active: %v", err)
	}
	if _, err := s.GetBlobForTenant("t", "new"); err == nil || !errors.Is(err, syscall.EACCES) {
		t.Fatalf("retired all keys err=%v", err)
	}
}

func TestTenantEncryptionRotationValidation(t *testing.T) {
	inner, _ := NewLocalBlobStore(t.TempDir())
	s, _ := NewTenantEncryptedBlobStore(inner, tkey('a'), map[string]string{"t": tkey('b')})
	if err := s.RetireTenantKey("t", "missing"); err == nil || !errors.Is(err, syscall.ENOENT) {
		t.Fatalf("retire missing err=%v", err)
	}
	if err := s.RetireTenantKey("unknown", "k"); err == nil || !errors.Is(err, syscall.EACCES) {
		t.Fatalf("retire unknown err=%v", err)
	}
	if err := s.RotateTenantKey("", "k", tkey('c')); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("rotate invalid err=%v", err)
	}
	if err := s.RotateTenantKey("t", "k3", "bad"); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("rotate bad key err=%v", err)
	}
}
