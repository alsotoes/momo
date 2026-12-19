package storage

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"syscall"

	"github.com/alsotoes/momo/src/common"
)

const (
	compressionMagic      = "MOMC"
	compressionVersion    = 1
	compressionHeaderSize = 16
	compressionCodecRaw   = 0
	compressionCodecGzip  = 1
)

// CompressedBlobStore is a BlobStore decorator that transparently compresses
// blobs with gzip (#1426). It sits ABOVE encryption in the factory stack:
// plaintext -> compress -> encrypt -> backend, so ciphertext is the stored
// form and reads invert both layers. Blobs without a magic header (legacy or
// raw inner data) are returned unchanged. A compressed stream that expands past
// the declared plaintext size is rejected with EBADMSG (bounded decompression).
type CompressedBlobStore struct {
	inner        BlobStore
	level        int
	minSize      int64
	maxPlaintext int64
	tempDir      string
}

var _ BlobStore = (*CompressedBlobStore)(nil)
var _ DurabilityOps = (*CompressedBlobStore)(nil)

// NewCompressedBlobStore wraps inner with gzip compression. cfg.Compression
// must be "gzip"; level is 1..9 and minSize > 0.
func NewCompressedBlobStore(inner BlobStore, cfg common.ConfigurationStorage, tempDir string) (*CompressedBlobStore, error) {
	if inner == nil {
		return nil, fmt.Errorf("compressed blob store requires an inner store: %w", syscall.EINVAL)
	}
	if cfg.Compression != "gzip" {
		return nil, fmt.Errorf("unsupported compression codec %q: %w", cfg.Compression, syscall.EINVAL)
	}
	level := cfg.CompressionLevel
	if level < 1 || level > 9 {
		return nil, fmt.Errorf("compression level %d must be in 1..9: %w", level, syscall.EINVAL)
	}
	minSize := cfg.CompressionMinSize
	if minSize <= 0 {
		return nil, fmt.Errorf("compression min size %d must be > 0: %w", minSize, syscall.EINVAL)
	}
	if tempDir == "" {
		tempDir = os.TempDir()
	}
	return &CompressedBlobStore{
		inner: inner, level: level, minSize: minSize,
		maxPlaintext: common.ResolveObjectLimits(cfg.MaxObjectSize).MaxObject,
		tempDir:      tempDir,
	}, nil
}

// SetSyncEnabled forwards the R3 per-blob fsync toggle to the inner backend.
func (c *CompressedBlobStore) SetSyncEnabled(on bool) {
	if t, ok := c.inner.(interface{ SetSyncEnabled(bool) }); ok {
		t.SetSyncEnabled(on)
	}
}

// SyncBlob forwards the R3 fsync barrier to the inner backend.
func (c *CompressedBlobStore) SyncBlob(hash string) error {
	if ops, ok := c.inner.(DurabilityOps); ok {
		return ops.SyncBlob(hash)
	}
	return nil
}

// SyncDir forwards the R3 directory barrier to the inner backend.
func (c *CompressedBlobStore) SyncDir(hash string) error {
	if ops, ok := c.inner.(DurabilityOps); ok {
		return ops.SyncDir(hash)
	}
	return nil
}

// BlobExists forwards the physical-presence probe when the inner store supports it.
func (c *CompressedBlobStore) BlobExists(hash string) (bool, error) {
	if p, ok := c.inner.(blobPresence); ok {
		return p.BlobExists(hash)
	}
	return true, nil
}

// Close closes the inner store.
func (c *CompressedBlobStore) Close() error { return c.inner.Close() }

// DeleteBlob forwards deletion to the inner store.
func (c *CompressedBlobStore) DeleteBlob(hash string) error { return c.inner.DeleteBlob(hash) }

func encodeCompressionHeader(codec byte, plaintext uint64) [compressionHeaderSize]byte {
	var h [compressionHeaderSize]byte
	copy(h[0:4], compressionMagic)
	h[4] = compressionVersion
	h[5] = codec
	binary.BigEndian.PutUint64(h[8:16], plaintext)
	return h
}

func parseCompressionHeader(h []byte) (codec byte, plaintext uint64, ok bool) {
	if len(h) != compressionHeaderSize || string(h[0:4]) != compressionMagic {
		return 0, 0, false
	}
	if h[4] != compressionVersion {
		return 0, 0, false
	}
	return h[5], binary.BigEndian.Uint64(h[8:16]), true
}

// maybeCompress returns the payload file to store (original or gzip spool),
// the codec byte, and the gzip temp path when a new temp file was created.
func (c *CompressedBlobStore) maybeCompress(orig *os.File, n int64) (payload *os.File, codec byte, tempName string, err error) {
	if n < c.minSize || n == 0 {
		if _, serr := orig.Seek(0, io.SeekStart); serr != nil {
			return nil, 0, "", fmt.Errorf("rewind plaintext: %w", syscall.EIO)
		}
		return orig, compressionCodecRaw, "", nil
	}
	comp, cerr := os.CreateTemp(c.tempDir, "momo-compress-gz-*")
	if cerr != nil {
		return nil, 0, "", fmt.Errorf("create gzip spool: %w", syscall.EIO)
	}
	compName := comp.Name()
	cleanup := func() {
		_ = comp.Close()
		_ = os.Remove(compName)
	}
	if _, serr := orig.Seek(0, io.SeekStart); serr != nil {
		cleanup()
		return nil, 0, "", fmt.Errorf("rewind plaintext: %w", syscall.EIO)
	}
	gw, gerr := gzip.NewWriterLevel(comp, c.level)
	if gerr != nil {
		cleanup()
		return nil, 0, "", fmt.Errorf("gzip writer: %w", gerr)
	}
	if _, cpErr := io.Copy(gw, orig); cpErr != nil {
		_ = gw.Close()
		cleanup()
		return nil, 0, "", fmt.Errorf("compress spool: %w", syscall.EIO)
	}
	if clErr := gw.Close(); clErr != nil {
		cleanup()
		return nil, 0, "", fmt.Errorf("close gzip writer: %w", syscall.EIO)
	}
	info, serr := comp.Stat()
	if serr != nil {
		cleanup()
		return nil, 0, "", fmt.Errorf("stat gzip spool: %w", syscall.EIO)
	}
	if info.Size() >= n {
		cleanup()
		if _, serr := orig.Seek(0, io.SeekStart); serr != nil {
			return nil, 0, "", fmt.Errorf("rewind plaintext: %w", syscall.EIO)
		}
		return orig, compressionCodecRaw, "", nil
	}
	if _, serr := comp.Seek(0, io.SeekStart); serr != nil {
		cleanup()
		return nil, 0, "", fmt.Errorf("rewind gzip spool: %w", syscall.EIO)
	}
	return comp, compressionCodecGzip, compName, nil
}

// PutBlob spools the plaintext, compresses it when it meets min_size and gets
// smaller, and stores header+payload (raw fallback when compression does not
// help). No expansion beyond the 16-byte header.
func (c *CompressedBlobStore) PutBlob(hash string, content io.Reader) (err error) {
	defer common.RecoverErr("CompressedBlobStore.PutBlob", &err)
	orig, err := os.CreateTemp(c.tempDir, "momo-compress-orig-*")
	if err != nil {
		return fmt.Errorf("create compression spool: %w", syscall.EIO)
	}
	origName := orig.Name()
	defer func() {
		_ = orig.Close()
		_ = os.Remove(origName)
	}()
	n, err := io.Copy(orig, content)
	if err != nil {
		return fmt.Errorf("spool plaintext: %w", syscall.EIO)
	}
	payloadFile, codec, tempName, err := c.maybeCompress(orig, n)
	if err != nil {
		return err
	}
	if tempName != "" {
		defer func() {
			_ = payloadFile.Close()
			_ = os.Remove(tempName)
		}()
	}
	hdr := encodeCompressionHeader(codec, uint64(n))
	return c.inner.PutBlob(hash, io.MultiReader(bytes.NewReader(hdr[:]), payloadFile))
}

// GetBlob reads the header and returns either a legacy/raw stream or a bounded
// gzip decompressor over the plaintext. Unknown version/magic is legacy raw;
// unknown codec or oversized declared plaintext is rejected.
func (c *CompressedBlobStore) GetBlob(hash string) (rc io.ReadCloser, err error) {
	defer func() {
		if r := recover(); r != nil {
			if rc != nil {
				_ = rc.Close()
			}
			rc = nil
			err = fmt.Errorf("panic in CompressedBlobStore.GetBlob: %v: %w", r, syscall.EIO)
		}
	}()
	innerRC, err := c.inner.GetBlob(hash)
	if err != nil {
		return nil, err
	}
	var hdr [compressionHeaderSize]byte
	n, rerr := io.ReadFull(innerRC, hdr[:])
	if rerr != nil && rerr != io.EOF && rerr != io.ErrUnexpectedEOF {
		_ = innerRC.Close()
		return nil, fmt.Errorf("read compression header: %w", syscall.EIO)
	}
	codec, plaintext, ok := parseCompressionHeader(hdr[:n])
	if !ok {
		// Legacy or outer raw data: replay whatever header bytes were consumed.
		return &multiReadCloser{Reader: io.MultiReader(bytes.NewReader(hdr[:n]), innerRC), closer: innerRC}, nil
	}
	if plaintext > uint64(c.maxPlaintext) {
		_ = innerRC.Close()
		return nil, fmt.Errorf("declared plaintext size %d exceeds max %d: %w", plaintext, c.maxPlaintext, syscall.EBADMSG)
	}
	switch codec {
	case compressionCodecRaw:
		return &multiReadCloser{Reader: io.LimitReader(innerRC, int64(plaintext)), closer: innerRC}, nil
	case compressionCodecGzip:
		gz, gerr := gzip.NewReader(innerRC)
		if gerr != nil {
			_ = innerRC.Close()
			return nil, fmt.Errorf("open gzip stream: %w: %w", syscall.EBADMSG, gerr)
		}
		return &decompressReadCloser{gz: gz, inner: innerRC, remaining: int64(plaintext)}, nil
	default:
		_ = innerRC.Close()
		return nil, fmt.Errorf("unknown compression codec %d: %w", codec, syscall.EBADMSG)
	}
}

type multiReadCloser struct {
	io.Reader
	closer io.Closer
}

func (m *multiReadCloser) Close() error { return m.closer.Close() }

type decompressReadCloser struct {
	gz        *gzip.Reader
	inner     io.Closer
	remaining int64
	done      bool
}

func (d *decompressReadCloser) Read(p []byte) (int, error) {
	if d.done {
		return 0, io.EOF
	}
	if d.remaining == 0 {
		return d.finish()
	}
	if int64(len(p)) > d.remaining {
		p = p[:d.remaining]
	}
	n, err := d.gz.Read(p)
	d.remaining -= int64(n)
	if err == io.EOF {
		if d.remaining != 0 {
			d.done = true
			return n, fmt.Errorf("truncated gzip payload: %w", syscall.EBADMSG)
		}
		d.done = true
		return n, io.EOF
	}
	if err != nil {
		d.done = true
		return n, fmt.Errorf("decompress gzip payload: %w: %w", syscall.EBADMSG, err)
	}
	return n, nil
}

// finish enforces exact plaintext length and lets gzip validate its trailer.
func (d *decompressReadCloser) finish() (int, error) {
	d.done = true
	var one [1]byte
	for i := 0; i < 8; i++ {
		n, err := d.gz.Read(one[:])
		if n > 0 {
			return 0, fmt.Errorf("gzip payload exceeds declared plaintext size: %w", syscall.EBADMSG)
		}
		if err == io.EOF {
			return 0, io.EOF
		}
		if err != nil {
			return 0, fmt.Errorf("gzip trailer check: %w: %w", syscall.EBADMSG, err)
		}
	}
	return 0, fmt.Errorf("gzip trailer incomplete: %w", syscall.EBADMSG)
}

func (d *decompressReadCloser) Close() error {
	_ = d.gz.Close()
	return d.inner.Close()
}
