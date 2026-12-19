package storage

import (
	"fmt"
	"io"
	"log"
	"syscall"

	"github.com/alsotoes/momo/src/common"
	momocrypto "github.com/alsotoes/momo/src/crypto"
)

// TenantEncryptedBlobStore provides explicit per-tenant key binding over an
// inner BlobStore (#1444). Tenant blobs live under the physical namespace
// tenantID + "/" + hash so identical content hashes cannot be read across
// tenants; legacy node-wide blobs remain accessible via the legacy fallback.
type TenantEncryptedBlobStore struct {
	inner     BlobStore
	defCipher *momocrypto.Cipher
	ciphers   map[string]*momocrypto.Cipher
}

var _ BlobStore = (*TenantEncryptedBlobStore)(nil)

// NewTenantEncryptedBlobStore wraps inner with a legacy/node-wide cipher
// (defaultEncKeyHex, optional when only tenant keys are used) and per-tenant
// keys (tenantID -> 64-hex key). Missing keys fail closed on tenant access.
func NewTenantEncryptedBlobStore(inner BlobStore, defaultEncKeyHex string, tenantKeys map[string]string) (*TenantEncryptedBlobStore, error) {
	if inner == nil {
		return nil, fmt.Errorf("tenant encrypted store requires inner store: %w", syscall.EINVAL)
	}
	var def *momocrypto.Cipher
	if defaultEncKeyHex != "" {
		c, err := momocrypto.NewCipherFromHex(defaultEncKeyHex)
		if err != nil {
			return nil, fmt.Errorf("default encryption cipher: %w", syscall.EINVAL)
		}
		def = c
	}
	ciphers := make(map[string]*momocrypto.Cipher, len(tenantKeys))
	for id, hexKey := range tenantKeys {
		if id == "" {
			return nil, fmt.Errorf("empty tenant id: %w", syscall.EINVAL)
		}
		c, err := momocrypto.NewCipherFromHex(hexKey)
		if err != nil {
			return nil, fmt.Errorf("tenant %q encryption key: %w", id, syscall.EINVAL)
		}
		ciphers[id] = c
	}
	return &TenantEncryptedBlobStore{inner: inner, defCipher: def, ciphers: ciphers}, nil
}

func tenantBlobKey(tenantID, hash string) string {
	return fmt.Sprintf("t-%x-%s", []byte(tenantID), hash)
}

// PutBlob keeps legacy node-wide behavior using the default cipher.
func (t *TenantEncryptedBlobStore) PutBlob(hash string, content io.Reader) error {
	if t.defCipher == nil {
		return fmt.Errorf("legacy encryption cipher not configured: %w", syscall.EACCES)
	}
	return encryptInto(t.inner, hash, t.defCipher, content)
}

// GetBlob reads a legacy node-wide blob using the default cipher.
func (t *TenantEncryptedBlobStore) GetBlob(hash string) (io.ReadCloser, error) {
	if t.defCipher == nil {
		return nil, fmt.Errorf("legacy encryption cipher not configured: %w", syscall.EACCES)
	}
	return decryptFrom(t.inner, hash, t.defCipher)
}

// PutBlobForTenant encrypts content under the tenant's key in its namespace.
func (t *TenantEncryptedBlobStore) PutBlobForTenant(tenantID, hash string, content io.Reader) error {
	cipher, ok := t.ciphers[tenantID]
	if !ok {
		return fmt.Errorf("missing encryption key for tenant %q: %w", tenantID, syscall.EACCES)
	}
	return encryptInto(t.inner, tenantBlobKey(tenantID, hash), cipher, content)
}

// GetBlobForTenant decrypts a tenant blob; missing key fails closed, missing
// tenant copy falls back to legacy node-wide blob when available. Never looks
// in another tenant's namespace (cross-tenant denial).
func (t *TenantEncryptedBlobStore) GetBlobForTenant(tenantID, hash string) (io.ReadCloser, error) {
	cipher, ok := t.ciphers[tenantID]
	if !ok {
		return nil, fmt.Errorf("missing encryption key for tenant %q: %w", tenantID, syscall.EACCES)
	}
	rc, err := decryptFrom(t.inner, tenantBlobKey(tenantID, hash), cipher)
	if err == nil {
		return rc, nil
	}
	if p, ok := t.inner.(blobPresence); !ok || !t.present(p, tenantBlobKey(tenantID, hash)) {
		// Compatible legacy fallback: pre-existing node-wide blob.
		if t.defCipher != nil {
			if lrc, lerr := decryptFrom(t.inner, hash, t.defCipher); lerr == nil {
				return lrc, nil
			}
		}
	}
	return nil, err
}

func (t *TenantEncryptedBlobStore) present(p blobPresence, key string) bool {
	exists, perr := p.BlobExists(key)
	return perr == nil && exists
}

func (t *TenantEncryptedBlobStore) DeleteBlob(hash string) error { return t.inner.DeleteBlob(hash) }
func (t *TenantEncryptedBlobStore) DeleteBlobForTenant(tenantID, hash string) error {
	return t.inner.DeleteBlob(tenantBlobKey(tenantID, hash))
}
func (t *TenantEncryptedBlobStore) Close() error { return t.inner.Close() }

func encryptInto(inner BlobStore, key string, cipher *momocrypto.Cipher, content io.Reader) (err error) {
	defer common.RecoverErr("TenantEncryptedBlobStore.Put", &err)
	pr, pw := io.Pipe()
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("CRITICAL: panic in tenant encryption goroutine: %v", r)
				_ = pw.CloseWithError(fmt.Errorf("panic in tenant encryption: %v: %w", r, syscall.EIO))
			}
		}()
		if eerr := cipher.EncryptStream(content, pw); eerr != nil {
			_ = pw.CloseWithError(fmt.Errorf("tenant encryption failed: %w", eerr))
			return
		}
		_ = pw.Close()
	}()
	if err := inner.PutBlob(key, pr); err != nil {
		_ = pr.Close()
		return fmt.Errorf("failed to store tenant encrypted blob: %w", err)
	}
	return nil
}

func decryptFrom(inner BlobStore, key string, cipher *momocrypto.Cipher) (result io.ReadCloser, err error) {
	var innerRC io.ReadCloser
	defer func() {
		if r := recover(); r != nil {
			if innerRC != nil {
				_ = innerRC.Close()
			}
			err = fmt.Errorf("panic in tenant decryption: %v: %w", r, syscall.EIO)
		}
	}()
	innerRC, err = inner.GetBlob(key)
	if err != nil {
		return nil, err
	}
	pr, pw := io.Pipe()
	go func() {
		defer func() { _ = innerRC.Close() }()
		if derr := cipher.DecryptStream(innerRC, pw); derr != nil {
			_ = pw.CloseWithError(fmt.Errorf("tenant decryption failed: %w", derr))
			return
		}
		_ = pw.Close()
	}()
	return pr, nil
}
