package storage

import (
	"fmt"
	"io"
	"log"
	"sync"
	"syscall"

	"github.com/alsotoes/momo/src/common"
	momocrypto "github.com/alsotoes/momo/src/crypto"
)

// TenantEncryptedBlobStore provides explicit per-tenant key binding over an
// inner BlobStore (#1444). Tenant blobs live under the physical namespace
// tenantID + "/" + hash so identical content hashes cannot be read across
// tenants; legacy node-wide blobs remain accessible via the legacy fallback.
type tenantCipher struct {
	id     string
	cipher *momocrypto.Cipher
}

type TenantEncryptedBlobStore struct {
	inner     BlobStore
	defCipher *momocrypto.Cipher
	ciphers   map[string][]tenantCipher // per tenant, active first
	mu        sync.RWMutex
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
	ciphers := make(map[string][]tenantCipher, len(tenantKeys))
	for id, hexKey := range tenantKeys {
		if id == "" {
			return nil, fmt.Errorf("empty tenant id: %w", syscall.EINVAL)
		}
		c, err := momocrypto.NewCipherFromHex(hexKey)
		if err != nil {
			return nil, fmt.Errorf("tenant %q encryption key: %w", id, syscall.EINVAL)
		}
		ciphers[id] = []tenantCipher{{cipher: c}}
	}
	return &TenantEncryptedBlobStore{inner: inner, defCipher: def, ciphers: ciphers}, nil
}

func tenantBlobKey(tenantID, hash string) string {
	return fmt.Sprintf("t-%x-%s", []byte(tenantID), hash)
}

// PutBlob keeps legacy node-wide behavior using the default cipher.
func (t *TenantEncryptedBlobStore) PutBlob(hash string, content io.Reader) (err error) {
	defer common.RecoverErr("TenantEncryptedBlobStore.PutBlob", &err)
	if t.defCipher == nil {
		return fmt.Errorf("legacy encryption cipher not configured: %w", syscall.EACCES)
	}
	return encryptInto(t.inner, hash, t.defCipher, content)
}

// GetBlob reads a legacy node-wide blob using the default cipher.
func (t *TenantEncryptedBlobStore) GetBlob(hash string) (rc io.ReadCloser, err error) {
	defer common.RecoverErr("TenantEncryptedBlobStore.GetBlob", &err)
	if t.defCipher == nil {
		return nil, fmt.Errorf("legacy encryption cipher not configured: %w", syscall.EACCES)
	}
	return decryptFrom(t.inner, hash, t.defCipher)
}

// RotateTenantKey makes keyID/keyHex the active tenant key while retaining
// older keys for decrypting existing blobs (bounded to 8 versions) (#1445).
func (t *TenantEncryptedBlobStore) RotateTenantKey(tenantID, keyID, keyHex string) (err error) {
	defer common.RecoverErr("TenantEncryptedBlobStore.RotateTenantKey", &err)
	if tenantID == "" || keyID == "" {
		return fmt.Errorf("rotation requires tenant id and key id: %w", syscall.EINVAL)
	}
	c, err := momocrypto.NewCipherFromHex(keyHex)
	if err != nil {
		return fmt.Errorf("tenant %q rotation key: %w", tenantID, syscall.EINVAL)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	list := t.ciphers[tenantID]
	next := []tenantCipher{{id: keyID, cipher: c}}
	for _, kc := range list {
		if kc.id == keyID {
			continue
		}
		next = append(next, kc)
		if len(next) >= 8 {
			break
		}
	}
	t.ciphers[tenantID] = next
	return nil
}

// RetireTenantKey removes a key version so blobs encrypted under it fail
// closed (crypto-shredding) unless another retained key can read them (#1445).
func (t *TenantEncryptedBlobStore) RetireTenantKey(tenantID, keyID string) (err error) {
	defer common.RecoverErr("TenantEncryptedBlobStore.RetireTenantKey", &err)
	t.mu.Lock()
	defer t.mu.Unlock()
	list, ok := t.ciphers[tenantID]
	if !ok {
		return fmt.Errorf("missing encryption key for tenant %q: %w", tenantID, syscall.EACCES)
	}
	kept := list[:0]
	found := false
	for _, kc := range list {
		if kc.id == keyID {
			found = true
			continue
		}
		kept = append(kept, kc)
	}
	if !found {
		return fmt.Errorf("key id %q not found for tenant %q: %w", keyID, tenantID, syscall.ENOENT)
	}
	if len(kept) == 0 {
		delete(t.ciphers, tenantID)
	} else {
		t.ciphers[tenantID] = kept
	}
	return nil
}

func tenantBlobKeyWithID(tenantID, keyID, hash string) string {
	if keyID == "" {
		return tenantBlobKey(tenantID, hash)
	}
	return fmt.Sprintf("t-%x-%x-%s", []byte(tenantID), []byte(keyID), hash)
}

// PutBlobForTenant encrypts content under the tenant's active key in its
// key-versioned namespace.
func (t *TenantEncryptedBlobStore) PutBlobForTenant(tenantID, hash string, content io.Reader) (err error) {
	defer common.RecoverErr("TenantEncryptedBlobStore.PutBlobForTenant", &err)
	t.mu.RLock()
	list, ok := t.ciphers[tenantID]
	t.mu.RUnlock()
	if !ok || len(list) == 0 {
		return fmt.Errorf("missing encryption key for tenant %q: %w", tenantID, syscall.EACCES)
	}
	active := list[0]
	return encryptInto(t.inner, tenantBlobKeyWithID(tenantID, active.id, hash), active.cipher, content)
}

// GetBlobForTenant decrypts a tenant blob; missing key fails closed, missing
// tenant copy falls back to legacy node-wide blob when available. Never looks
// in another tenant's namespace (cross-tenant denial).
func (t *TenantEncryptedBlobStore) GetBlobForTenant(tenantID, hash string) (result io.ReadCloser, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Panic recovered in TenantEncryptedBlobStore.GetBlobForTenant: %v", r)
			result, err = nil, fmt.Errorf("panic in tenant get: %v: %w", r, syscall.EIO)
		}
	}()
	t.mu.RLock()
	list, ok := t.ciphers[tenantID]
	t.mu.RUnlock()
	if !ok || len(list) == 0 {
		return nil, fmt.Errorf("missing encryption key for tenant %q: %w", tenantID, syscall.EACCES)
	}
	presence, _ := t.inner.(blobPresence)
	for _, kc := range list {
		key := tenantBlobKeyWithID(tenantID, kc.id, hash)
		if presence != nil && !t.present(presence, key) {
			continue
		}
		rc, err := decryptFrom(t.inner, key, kc.cipher)
		if err == nil {
			return rc, nil
		}
	}
	// Compatible legacy fallback: pre-existing node-wide or untagged tenant blob.
	if t.defCipher != nil {
		if lrc, lerr := decryptFrom(t.inner, hash, t.defCipher); lerr == nil {
			return lrc, nil
		}
	}
	return nil, fmt.Errorf("tenant blob not found for %q key versions: %w", tenantID, syscall.ENOENT)
}

func (t *TenantEncryptedBlobStore) present(p blobPresence, key string) bool {
	exists, perr := p.BlobExists(key)
	return perr == nil && exists
}

func (t *TenantEncryptedBlobStore) DeleteBlob(hash string) (err error) {
	defer common.RecoverErr("TenantEncryptedBlobStore.DeleteBlob", &err)
	return t.inner.DeleteBlob(hash)
}
func (t *TenantEncryptedBlobStore) DeleteBlobForTenant(tenantID, hash string) (err error) {
	defer common.RecoverErr("TenantEncryptedBlobStore.DeleteBlobForTenant", &err)
	keys := []string{tenantBlobKey(tenantID, hash)}
	t.mu.RLock()
	list := t.ciphers[tenantID]
	t.mu.RUnlock()
	for _, kc := range list {
		keys = append(keys, tenantBlobKeyWithID(tenantID, kc.id, hash))
	}
	for _, key := range keys {
		if err := t.inner.DeleteBlob(key); err != nil {
			return err
		}
	}
	return nil
}
func (t *TenantEncryptedBlobStore) Close() (err error) {
	defer common.RecoverErr("TenantEncryptedBlobStore.Close", &err)
	return t.inner.Close()
}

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
		if derr := decryptToPipe(cipher, innerRC, pw); derr != nil {
			_ = pw.CloseWithError(fmt.Errorf("tenant decryption failed: %w", derr))
		}
	}()
	return pr, nil
}

// decryptToPipe streams decryption into pw and carries the goroutine panic
// boundary (Rule 37); the caller closes pw with the returned error.
func decryptToPipe(cipher *momocrypto.Cipher, innerRC io.ReadCloser, pw *io.PipeWriter) (err error) {
	defer common.RecoverErr("TenantEncryptedBlobStore.Get", &err)
	defer func() { _ = innerRC.Close() }()
	if derr := cipher.DecryptStream(innerRC, pw); derr != nil {
		return derr
	}
	return pw.Close()
}
