package storage

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"syscall"
	"time"

	"github.com/alsotoes/momo/src/common"
)

const (
	tenantArchiveVersion  = 1
	tenantArchiveMaxObjs  = 1000
	tenantArchiveMaxBytes = 16 << 20
)

type TenantArchiveObject struct {
	Name       string `json:"name"`
	Hash       string `json:"hash"`
	Size       int64  `json:"size"`
	RemotePath string `json:"remote_path"`
	ModTime    int64  `json:"mod_time"`
	Content    string `json:"content_base64"`
	Checksum   string `json:"content_sha256"`
}

type TenantArchive struct {
	Version   int                   `json:"version"`
	TenantID  string                `json:"tenant_id"`
	CreatedAt int64                 `json:"created_at"`
	Objects   []TenantArchiveObject `json:"objects"`
}

// ExportTenantArchive exports tenant-prefixed ("tenantID/") objects with content
// as a verifiable portable JSON archive (#1461).
func (s *CASStore) ExportTenantArchive(tenantID string) (data []byte, err error) {
	defer common.RecoverErr("CASStore.ExportTenantArchive", &err)
	if tenantID == "" || strings.ContainsAny(tenantID, "/\\") {
		return nil, fmt.Errorf("invalid tenant id: %w", syscall.EINVAL)
	}
	prefix := tenantID + "/"
	list, lerr := s.SearchMetadata(MetadataFilter{Prefix: prefix, Limit: tenantArchiveMaxObjs + 1})
	if lerr != nil {
		return nil, lerr
	}
	if len(list) > tenantArchiveMaxObjs {
		return nil, fmt.Errorf("tenant archive exceeds %d objects: %w", tenantArchiveMaxObjs, syscall.EFBIG)
	}
	arch := TenantArchive{Version: tenantArchiveVersion, TenantID: tenantID, CreatedAt: time.Now().UTC().UnixNano()}
	var total int64
	for _, m := range list {
		rc, _, gerr := s.Get(m.Name)
		if gerr != nil {
			return nil, gerr
		}
		body, rerr := io.ReadAll(io.LimitReader(rc, tenantArchiveMaxBytes-total+1))
		_ = rc.Close()
		if rerr != nil {
			return nil, fmt.Errorf("read %s: %w", m.Name, syscall.EIO)
		}
		total += int64(len(body))
		if total > tenantArchiveMaxBytes {
			return nil, fmt.Errorf("tenant archive exceeds %d bytes: %w", tenantArchiveMaxBytes, syscall.EFBIG)
		}
		sum := sha256.Sum256(body)
		arch.Objects = append(arch.Objects, TenantArchiveObject{
			Name: m.Name, Hash: m.Hash, Size: m.Size, RemotePath: m.RemotePath, ModTime: m.ModTime,
			Content: base64.StdEncoding.EncodeToString(body), Checksum: hex.EncodeToString(sum[:]),
		})
	}
	data, err = json.Marshal(arch)
	if err != nil {
		return nil, fmt.Errorf("marshal tenant archive: %w", syscall.EIO)
	}
	return data, nil
}

// VerifyTenantArchive validates archive structure, object count and checksums (#1461).
func VerifyTenantArchive(data []byte) (TenantArchive, error) {
	var arch TenantArchive
	if err := json.Unmarshal(data, &arch); err != nil {
		return arch, fmt.Errorf("invalid tenant archive: %w", syscall.EBADMSG)
	}
	if arch.Version != tenantArchiveVersion || arch.TenantID == "" {
		return arch, fmt.Errorf("unsupported tenant archive: %w", syscall.EBADMSG)
	}
	if len(arch.Objects) > tenantArchiveMaxObjs {
		return arch, fmt.Errorf("tenant archive too many objects: %w", syscall.EFBIG)
	}
	for _, o := range arch.Objects {
		body, err := base64.StdEncoding.DecodeString(o.Content)
		if err != nil {
			return arch, fmt.Errorf("bad archive content %s: %w", o.Name, syscall.EBADMSG)
		}
		sum := sha256.Sum256(body)
		if hex.EncodeToString(sum[:]) != o.Checksum {
			return arch, fmt.Errorf("checksum mismatch for %s: %w", o.Name, common.ErrIntegrityMismatch)
		}
	}
	return arch, nil
}

// EraseTenant deletes tenant-prefixed namespace objects and tenant config (#1461).
func (s *CASStore) EraseTenant(tenantID string) (deleted int, err error) {
	defer common.RecoverErr("CASStore.EraseTenant", &err)
	if tenantID == "" || strings.ContainsAny(tenantID, "/\\") {
		return 0, fmt.Errorf("invalid tenant id: %w", syscall.EINVAL)
	}
	list, lerr := s.SearchMetadata(MetadataFilter{Prefix: tenantID + "/", Limit: 1000})
	if lerr != nil {
		return 0, lerr
	}
	for _, m := range list {
		if derr := s.Delete(m.Name); derr != nil {
			return deleted, derr
		}
		deleted++
	}
	if _, cerr := s.GetTenantConfig(tenantID); cerr == nil {
		if derr := s.DeleteTenantConfig(tenantID); derr != nil {
			return deleted, derr
		}
	}
	return deleted, nil
}

// VerifyTenantErased reports residual tenant namespace/config data (#1461).
func (s *CASStore) VerifyTenantErased(tenantID string) error {
	if tenantID == "" || strings.ContainsAny(tenantID, "/\\") {
		return fmt.Errorf("invalid tenant id: %w", syscall.EINVAL)
	}
	list, err := s.SearchMetadata(MetadataFilter{Prefix: tenantID + "/", Limit: 1})
	if err != nil {
		return err
	}
	if len(list) > 0 {
		return fmt.Errorf("tenant %q still has %d namespace object(s): %w", tenantID, len(list), syscall.EBUSY)
	}
	if _, cerr := s.GetTenantConfig(tenantID); cerr == nil {
		return fmt.Errorf("tenant %q config still present: %w", tenantID, syscall.EBUSY)
	}
	return nil
}
