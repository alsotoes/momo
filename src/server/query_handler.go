package server

import (
	"encoding/binary"
	"fmt"
	"log"
	"strings"
	"syscall"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/p2p"
	"github.com/alsotoes/momo/src/storage"
)

// StorageQueryHandler implements p2p.QueryHandler over the local CAS store.
// It enables scatter-gather queries for list/get/has operations across the cluster.
type StorageQueryHandler struct {
	store storage.Store
}

// NewStorageQueryHandler creates a new StorageQueryHandler.
func NewStorageQueryHandler(store storage.Store) *StorageQueryHandler {
	return &StorageQueryHandler{store: store}
}

// HandleQuery processes a scatter-gather query locally and returns the encoded result.
func (h *StorageQueryHandler) HandleQuery(qt p2p.QueryType, data []byte) ([]byte, error) {
	switch qt {
	case p2p.QueryList:
		return h.handleList()
	case p2p.QueryGet:
		return h.handleGet(data)
	case p2p.QueryHas:
		return h.handleHas(data)
	case p2p.QueryDelete:
		return h.handleDelete(data)
	default:
		return nil, fmt.Errorf("unknown query type: %d", qt)
	}
}

// handleList returns all local files as binary-encoded FileMetadata list.
func (h *StorageQueryHandler) handleList() (result []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Recovered from panic in handleList: %v", r)
			err = fmt.Errorf("panic in handleList: %v: %w", r, syscall.EIO)
		}
	}()

	files, err := h.store.List()
	if err != nil {
		return nil, err
	}
	return EncodeFileMetadataList(files), nil
}

// parseAndValidateName parses and validates a file name from query data.
func parseAndValidateName(data []byte) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("empty file name: %w", syscall.EINVAL)
	}
	name := string(data)
	if len(name) > common.FileInfoLength {
		return "", fmt.Errorf("name exceeds max length %d: %w", common.FileInfoLength, syscall.EBADMSG)
	}
	if strings.ContainsAny(name, "\r\n") {
		return "", fmt.Errorf("invalid characters in name: %w", syscall.EBADMSG)
	}
	// 🛡️ Sentinel: Sanitize name to prevent path traversal using common validation logic.
	if err := common.ValidatePath(name); err != nil {
		return "", err
	}
	return name, nil
}

// handleGet returns metadata for a specific file.
func (h *StorageQueryHandler) handleGet(data []byte) (result []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Recovered from panic in handleGet: %v", r)
			err = fmt.Errorf("panic in handleGet: %v: %w", r, syscall.EIO)
		}
	}()

	name, err := parseAndValidateName(data)
	if err != nil {
		return nil, err
	}
	// Only metadata is needed for a QueryGet; use GetMeta so the content
	// stream is not opened unnecessarily on large blobs/S3 backends (issue #660).
	meta, err := h.store.GetMeta(name)
	if err != nil {
		return nil, err
	}
	return EncodeFileMetadataList([]common.FileMetadata{meta}), nil
}

// handleHas checks if a hash exists in the local store.
func (h *StorageQueryHandler) handleHas(data []byte) (result []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Recovered from panic in handleHas: %v", r)
			err = fmt.Errorf("panic in handleHas: %v: %w", r, syscall.EIO)
		}
	}()

	if len(data) == 0 {
		return nil, fmt.Errorf("empty hash: %w", syscall.EINVAL)
	}
	hash := string(data)
	if len(hash) > common.FileInfoLength {
		return nil, fmt.Errorf("hash exceeds max length %d: %w", common.FileInfoLength, syscall.EBADMSG)
	}
	if strings.ContainsAny(hash, "\r\n") {
		return nil, fmt.Errorf("invalid characters in hash: %w", syscall.EBADMSG)
	}
	// 🛡️ Sentinel: Sanitize hash immediately to prevent path traversal in local storage queries.
	if common.HasPathTraversalChars(hash) {
		return nil, fmt.Errorf("invalid hash: %w", syscall.EBADMSG)
	}
	exists, err := h.store.Has(hash)
	if err != nil {
		return nil, err
	}
	result = make([]byte, 1)
	if exists {
		result[0] = 1
	}
	return result, nil
}

// handleDelete deletes a file by name from the local store.
// This is invoked by remote peers via scatter-gather to propagate deletes.
func (h *StorageQueryHandler) handleDelete(data []byte) (result []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Recovered from panic in handleDelete: %v", r)
			err = fmt.Errorf("panic in handleDelete: %v: %w", r, syscall.EIO)
		}
	}()

	name, err := parseAndValidateName(data)
	if err != nil {
		return nil, err
	}
	if err := h.store.Delete(name); err != nil {
		return nil, err
	}
	result = make([]byte, 1)
	result[0] = 1
	return result, nil
}

// EncodeFileMetadataList serializes a list of FileMetadata into binary.
// Format: [4B count] [for each: 4B nameLen + name + 4B hashLen + hash + 8B size + 4B pathLen + path + 8B modtime]
// Uses dynamic length prefixes (not fixed 64-byte buffers), so Rule 35's
// 64-byte padding limit does not apply here. Buffer is pre-sized exactly
// and copy() prevents overflow.
//
// 🛡️ Sentinel: Entries whose name/hash exceed FileInfoLength or whose remote
// path exceeds MaxPathLength are skipped. DecodeFileMetadataList rejects such
// entries (Rule 32); encoding them would produce a list that every peer
// silently drops on decode, so they are excluded here instead (fix #665).
// Metadata comes from trusted local store.
func EncodeFileMetadataList(files []common.FileMetadata) []byte {
	// Pre-filter: drop entries that DecodeFileMetadataList would reject.
	filtered := make([]common.FileMetadata, 0, len(files))
	for _, f := range files {
		if len(f.Name) > common.FileInfoLength {
			continue
		}
		if len(f.Hash) > common.FileInfoLength {
			continue
		}
		if len(f.RemotePath) > common.MaxPathLength {
			continue
		}
		filtered = append(filtered, f)
	}

	size := 4
	for _, f := range filtered {
		size += 4 + len(f.Name) + 4 + len(f.Hash) + 8 + 4 + len(f.RemotePath) + 8
	}
	buf := make([]byte, size)
	binary.BigEndian.PutUint32(buf[0:4], uint32(len(filtered)))
	off := 4
	for _, f := range filtered {
		binary.BigEndian.PutUint32(buf[off:off+4], uint32(len(f.Name)))
		off += 4
		copy(buf[off:], f.Name)
		off += len(f.Name)
		binary.BigEndian.PutUint32(buf[off:off+4], uint32(len(f.Hash)))
		off += 4
		copy(buf[off:], f.Hash)
		off += len(f.Hash)
		binary.BigEndian.PutUint64(buf[off:off+8], uint64(f.Size))
		off += 8
		binary.BigEndian.PutUint32(buf[off:off+4], uint32(len(f.RemotePath)))
		off += 4
		copy(buf[off:], f.RemotePath)
		off += len(f.RemotePath)
		binary.BigEndian.PutUint64(buf[off:off+8], uint64(f.ModTime))
		off += 8
	}
	return buf
}

// DecodeFileMetadataList deserializes a binary FileMetadata list.
func DecodeFileMetadataList(data []byte) (result []common.FileMetadata, err error) {
	return DecodeFileMetadataListLimited(data, common.DefaultMaxObjectSize)
}

// DecodeFileMetadataListLimited decodes a list, rejecting entries above maxObject.
func DecodeFileMetadataListLimited(data []byte, maxObject int64) (result []common.FileMetadata, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Recovered from panic in DecodeFileMetadataList: %v", r)
			err = fmt.Errorf("panic in DecodeFileMetadataList: %v: %w", r, syscall.EIO)
		}
	}()

	if len(data) < 4 {
		return nil, fmt.Errorf("file metadata list too short: %w", syscall.EINVAL)
	}
	count := int(binary.BigEndian.Uint32(data[0:4]))
	off := 4
	maxCount := (len(data) - 4) / 28
	if count > maxCount {
		return nil, fmt.Errorf("file metadata list count %d exceeds max %d for data length %d: %w", count, maxCount, len(data), syscall.EBADMSG)
	}
	files := make([]common.FileMetadata, 0, count)
	for i := 0; i < count; i++ {
		entry, next, eerr := decodeMetadataEntry(data, off, i, maxObject)
		if eerr != nil {
			return nil, eerr
		}
		off = next
		files = append(files, entry)
	}
	return files, nil
}

// decodeMetadataEntry decodes one variable-length entry, returning the offset
// after it.
func decodeMetadataEntry(data []byte, off, i int, maxObject int64) (common.FileMetadata, int, error) {
	var meta common.FileMetadata
	var err error

	if meta.Name, off, err = readMetadataField(data, off, common.FileInfoLength, "name", i); err != nil {
		return meta, 0, err
	}
	if meta.Hash, off, err = readMetadataField(data, off, common.FileInfoLength, "hash", i); err != nil {
		return meta, 0, err
	}
	if meta.Size, off, err = readMetadataU64(data, off, "size", i); err != nil {
		return meta, 0, err
	}
	if meta.RemotePath, off, err = readMetadataField(data, off, common.MaxPathLength, "path", i); err != nil {
		return meta, 0, err
	}
	if meta.ModTime, off, err = readMetadataU64(data, off, "modtime", i); err != nil {
		return meta, 0, err
	}
	if err := validateMetadataEntry(meta, i, maxObject); err != nil {
		return meta, 0, err
	}
	return meta, off, nil
}

// readMetadataField reads a length-prefixed bounded string field.
func readMetadataField(data []byte, off, maxLen int, what string, i int) (string, int, error) {
	if off+4 > len(data) {
		return "", 0, fmt.Errorf("truncated %s length at entry %d", what, i)
	}
	n := int(binary.BigEndian.Uint32(data[off : off+4]))
	off += 4
	// 🛡️ Sentinel (Rule 32): Validate length bounds to prevent resource exhaustion from malicious peers.
	if n > maxLen {
		return "", 0, fmt.Errorf("%s length %d exceeds max %d at entry %d: %w", what, n, maxLen, i, syscall.EBADMSG)
	}
	if off+n > len(data) {
		return "", 0, fmt.Errorf("truncated %s at entry %d", what, i)
	}
	return string(data[off : off+n]), off + n, nil
}

// readMetadataU64 reads a big-endian uint64 field.
func readMetadataU64(data []byte, off int, what string, i int) (int64, int, error) {
	if off+8 > len(data) {
		return 0, 0, fmt.Errorf("truncated %s at entry %d", what, i)
	}
	return int64(binary.BigEndian.Uint64(data[off : off+8])), off + 8, nil
}

// validateMetadataEntry sanitizes decoded metadata to prevent path traversal
// and resource exhaustion from malicious peers.
func validateMetadataEntry(meta common.FileMetadata, i int, maxObject int64) error {
	if strings.ContainsAny(meta.Hash, "\r\n") || strings.ContainsAny(meta.Name, "\r\n") || strings.ContainsAny(meta.RemotePath, "\r\n") {
		return fmt.Errorf("invalid characters (CRLF) in metadata at entry %d: %w", i, syscall.EBADMSG)
	}
	if common.HasPathTraversalChars(meta.Hash) {
		return fmt.Errorf("invalid hash at entry %d: %w", i, syscall.EBADMSG)
	}
	if err := common.ValidatePath(meta.Name); err != nil {
		return fmt.Errorf("invalid name at entry %d: %w", i, err)
	}
	if meta.Size < 0 || meta.Size > maxObject {
		return fmt.Errorf("invalid file size at entry %d: %w", i, syscall.EBADMSG)
	}
	return nil
}

// fileKey uniquely identifies a file entry as a name+hash pair. Files with the
// same content hash but different names (dedup aliases) are distinct entries.
type fileKey struct {
	name string
	hash string
}

// MergeFileMetadataLists merges multiple file lists and deduplicates by
// name+hash. Alternate names for the same content hash (legitimate dedup
// aliases) are all kept, while identical name+hash entries from different
// node lists are collapsed (fix #664).
func MergeFileMetadataLists(lists ...[]common.FileMetadata) []common.FileMetadata {
	total := 0
	for _, list := range lists {
		total += len(list)
	}
	// ⚡ Bolt: Pre-allocate map and use struct{} for zero-byte memory overhead instead of bool.
	seen := make(map[fileKey]struct{}, total)
	// ⚡ Bolt: Pre-allocate slice capacity to prevent dynamic re-sizing and reduce heap allocations.
	merged := make([]common.FileMetadata, 0, total)
	for _, list := range lists {
		for _, f := range list {
			key := fileKey{name: f.Name, hash: f.Hash}
			if _, ok := seen[key]; !ok {
				seen[key] = struct{}{}
				merged = append(merged, f)
			}
		}
	}
	return merged
}
