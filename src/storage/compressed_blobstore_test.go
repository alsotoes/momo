package storage

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"strings"
	"syscall"
	"testing"

	"github.com/alsotoes/momo/src/common"
)

type spyCompressInner struct {
	stored    []byte
	exists    bool
	syncCalls bool
}

func (s *spyCompressInner) PutBlob(hash string, content io.Reader) error {
	b, err := io.ReadAll(content)
	if err != nil {
		return err
	}
	s.stored = b
	return nil
}
func (s *spyCompressInner) GetBlob(hash string) (io.ReadCloser, error) {
	if s.stored == nil {
		return nil, syscall.ENOENT
	}
	return io.NopCloser(bytes.NewReader(s.stored)), nil
}
func (s *spyCompressInner) DeleteBlob(hash string) error    { s.stored = nil; return nil }
func (s *spyCompressInner) Close() error                    { return nil }
func (s *spyCompressInner) SetSyncEnabled(bool)             { s.syncCalls = true }
func (s *spyCompressInner) BlobExists(string) (bool, error) { return s.exists, nil }

func compressCfg(level int, min int64) common.ConfigurationStorage {
	return common.ConfigurationStorage{Compression: "gzip", CompressionLevel: level, CompressionMinSize: min, MaxObjectSize: 1 << 20}
}

func readAllFrom(c *CompressedBlobStore, hash string) ([]byte, error) {
	rc, err := c.GetBlob(hash)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	return io.ReadAll(rc)
}

func TestCompressedBlobStoreCompressibleRoundTrip(t *testing.T) {
	inner := &spyCompressInner{}
	c, err := NewCompressedBlobStore(inner, compressCfg(5, 16), t.TempDir())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	compressible := []byte(strings.Repeat("momo-compressible-text-", 200))
	if err := c.PutBlob("h1", bytes.NewReader(compressible)); err != nil {
		t.Fatalf("put compressible: %v", err)
	}
	if len(inner.stored) >= len(compressible) {
		t.Fatalf("compressible stored %d bytes, want smaller than %d", len(inner.stored), len(compressible))
	}
	if codec, plain, ok := parseCompressionHeader(inner.stored[:compressionHeaderSize]); !ok || codec != compressionCodecGzip || plain != uint64(len(compressible)) {
		t.Fatalf("header codec=%d plain=%d ok=%v", codec, plain, ok)
	}
	got, err := readAllFrom(c, "h1")
	if err != nil || !bytes.Equal(got, compressible) {
		t.Fatalf("roundtrip mismatch err=%v", err)
	}
}

func TestCompressedBlobStoreRawFallbacks(t *testing.T) {
	inner := &spyCompressInner{}
	c, err := NewCompressedBlobStore(inner, compressCfg(5, 16), t.TempDir())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	random := make([]byte, 4096)
	_, _ = rand.Read(random)
	if err := c.PutBlob("h2", bytes.NewReader(random)); err != nil {
		t.Fatalf("put random: %v", err)
	}
	if codec, _, _ := parseCompressionHeader(inner.stored[:compressionHeaderSize]); codec != compressionCodecRaw {
		t.Fatalf("random codec = %d, want raw", codec)
	}
	if len(inner.stored) != compressionHeaderSize+len(random) {
		t.Fatalf("raw stored %d bytes, want %d", len(inner.stored), compressionHeaderSize+len(random))
	}
	if got, err := readAllFrom(c, "h2"); err != nil || !bytes.Equal(got, random) {
		t.Fatalf("raw roundtrip err=%v", err)
	}
	for _, tc := range []struct {
		hash string
		data []byte
	}{{"h3", []byte("tiny")}, {"h4", nil}} {
		if err := c.PutBlob(tc.hash, bytes.NewReader(tc.data)); err != nil {
			t.Fatalf("put %s: %v", tc.hash, err)
		}
		if codec, _, _ := parseCompressionHeader(inner.stored[:compressionHeaderSize]); codec != compressionCodecRaw {
			t.Fatalf("%s codec = %d, want raw", tc.hash, codec)
		}
		if got, err := readAllFrom(c, tc.hash); err != nil || !bytes.Equal(got, tc.data) {
			t.Fatalf("%s roundtrip mismatch err=%v", tc.hash, err)
		}
	}
}

func TestCompressedBlobStoreLegacyCorruptAndBounds(t *testing.T) {
	inner := &spyCompressInner{stored: []byte("legacy raw bytes without header")}
	c, err := NewCompressedBlobStore(inner, compressCfg(5, 1), t.TempDir())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	rc, err := c.GetBlob("legacy")
	if err != nil {
		t.Fatalf("legacy get: %v", err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(got) != "legacy raw bytes without header" {
		t.Fatalf("legacy = %q", got)
	}

	// Unknown codec is rejected.
	hdr := encodeCompressionHeader(99, 1)
	inner.stored = append(hdr[:], 'x')
	if _, err := c.GetBlob("badcodec"); err == nil || !errors.Is(err, syscall.EBADMSG) {
		t.Fatalf("unknown codec err = %v, want EBADMSG", err)
	}

	// Declared plaintext above max object guard is rejected.
	hdr = encodeCompressionHeader(compressionCodecRaw, uint64(2<<20))
	inner.stored = append(hdr[:], 'x')
	if _, err := c.GetBlob("big"); err == nil || !errors.Is(err, syscall.EBADMSG) {
		t.Fatalf("oversize declared err = %v, want EBADMSG", err)
	}

	// Truncated/corrupt gzip errors.
	hdr = encodeCompressionHeader(compressionCodecGzip, 100)
	inner.stored = append(hdr[:], []byte("not-gzip")...)
	if _, err := c.GetBlob("corrupt"); err == nil {
		t.Fatal("corrupt gzip must error")
	}

	// Valid gzip with wrong declared length errors on read.
	inner.stored = nil
	payload := []byte(strings.Repeat("aaaa", 100))
	putC, _ := NewCompressedBlobStore(inner, compressCfg(1, 1), t.TempDir())
	if err := putC.PutBlob("g", bytes.NewReader(payload)); err != nil {
		t.Fatalf("put: %v", err)
	}
	hdr = encodeCompressionHeader(compressionCodecGzip, 10) // shorter than actual
	inner.stored = append(hdr[:], inner.stored[compressionHeaderSize:]...)
	rc, err = c.GetBlob("g")
	if err != nil {
		t.Fatalf("open wrong-length: %v", err)
	}
	_, rerr := io.ReadAll(rc)
	_ = rc.Close()
	if rerr == nil || !errors.Is(rerr, syscall.EBADMSG) {
		t.Fatalf("wrong declared length read err = %v, want EBADMSG", rerr)
	}
}

func TestCompressedBlobStoreCapabilities(t *testing.T) {
	inner := &spyCompressInner{exists: true}
	c, err := NewCompressedBlobStore(inner, compressCfg(5, 1), t.TempDir())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	ok, err := c.BlobExists("h")
	if err != nil || !ok {
		t.Fatalf("BlobExists = %v,%v", ok, err)
	}
	c.SetSyncEnabled(false)
	if !inner.syncCalls {
		t.Fatal("SetSyncEnabled must forward")
	}
	if err := c.SyncBlob("h"); err != nil {
		t.Fatalf("SyncBlob unsupported inner should nil: %v", err)
	}
	if err := c.SyncDir("h"); err != nil {
		t.Fatalf("SyncDir unsupported inner should nil: %v", err)
	}
	if err := c.DeleteBlob("h"); err != nil {
		t.Fatalf("DeleteBlob: %v", err)
	}
	if _, err := c.GetBlob("missing"); err == nil {
		t.Fatal("missing blob should error")
	}
	if err := c.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestCompressedBlobStoreEncryptionOrder(t *testing.T) {
	inner := &spyCompressInner{}
	key := strings.Repeat("ab", 32)
	enc, err := NewEncryptedBlobStore(inner, key)
	if err != nil {
		t.Fatalf("enc: %v", err)
	}
	stack, err := NewCompressedBlobStore(enc, compressCfg(5, 16), t.TempDir())
	if err != nil {
		t.Fatalf("comp: %v", err)
	}
	payload := []byte(strings.Repeat("secret-compressible-", 100))
	if err := stack.PutBlob("eh", bytes.NewReader(payload)); err != nil {
		t.Fatalf("put: %v", err)
	}
	if bytes.Contains(inner.stored, []byte("secret-compressible")) {
		t.Fatal("stored bytes must be encrypted, not plaintext")
	}
	rc, err := stack.GetBlob("eh")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(got, payload) {
		t.Fatal("encrypted compressed roundtrip mismatch")
	}
}

func TestCompressedStoreCASRoundTripWithEncryption(t *testing.T) {
	dataDir := t.TempDir()
	key := strings.Repeat("cd", 32)
	cfg := common.ConfigurationStorage{
		Backend: common.BackendLocal, Compression: "gzip", CompressionLevel: 5,
		CompressionMinSize: 16, MaxObjectSize: 1 << 20, VerifyOnRead: true,
		Durability: "none",
	}
	st, err := NewStore(cfg, &common.Daemon{Data: dataDir}, key)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer func() { _ = st.Close() }()
	payload := []byte(strings.Repeat("cas-compress-encrypt-", 500))
	h := common.HashBytes(payload)
	if err := st.Put("obj", h, int64(len(payload)), "", bytes.NewReader(payload)); err != nil {
		t.Fatalf("Put: %v", err)
	}
	rc, meta, err := st.Get("obj")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	got, rerr := io.ReadAll(rc)
	_ = rc.Close()
	if rerr != nil {
		t.Fatalf("read: %v", rerr)
	}
	if !bytes.Equal(got, payload) || meta.Hash != h || meta.Size != int64(len(payload)) {
		t.Fatalf("roundtrip mismatch meta=%+v", meta)
	}
}

func TestCompressedBlobStoreDecompressExactAndTrailer(t *testing.T) {
	inner := &spyCompressInner{}
	cfg := compressCfg(5, 1)
	c, err := NewCompressedBlobStore(inner, cfg, t.TempDir())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	payload := []byte(strings.Repeat("trailer-check-", 500))
	if err := c.PutBlob("t", bytes.NewReader(payload)); err != nil {
		t.Fatalf("put: %v", err)
	}
	// Header declares fewer bytes than the gzip stream produces -> extra bytes error.
	hdr := encodeCompressionHeader(compressionCodecGzip, 100)
	inner.stored = append(hdr[:], inner.stored[compressionHeaderSize:]...)
	rc, err := c.GetBlob("t")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	_, rerr := io.ReadAll(rc)
	_ = rc.Close()
	if rerr == nil || !errors.Is(rerr, syscall.EBADMSG) {
		t.Fatalf("extra-data err = %v, want EBADMSG", rerr)
	}

	// Header declares more than the stream produces -> truncated error.
	inner.stored = nil
	if err := c.PutBlob("t", bytes.NewReader(payload)); err != nil {
		t.Fatalf("put2: %v", err)
	}
	longHdr := encodeCompressionHeader(compressionCodecGzip, uint64(len(payload)+100))
	inner.stored = append(longHdr[:], inner.stored[compressionHeaderSize:]...)
	rc, err = c.GetBlob("t")
	if err != nil {
		t.Fatalf("open2: %v", err)
	}
	_, rerr = io.ReadAll(rc)
	_ = rc.Close()
	if rerr == nil || !errors.Is(rerr, syscall.EBADMSG) {
		t.Fatalf("truncated err = %v, want EBADMSG", rerr)
	}

}

func TestCompressedBlobStoreExactLengthRead(t *testing.T) {
	inner := &spyCompressInner{}
	c, err := NewCompressedBlobStore(inner, compressCfg(5, 1), t.TempDir())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	payload := []byte(strings.Repeat("exact-length-", 300))
	if err := c.PutBlob("t", bytes.NewReader(payload)); err != nil {
		t.Fatalf("put: %v", err)
	}
	rc, err := c.GetBlob("t")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	got, rerr := io.ReadAll(rc)
	if rerr != nil || !bytes.Equal(got, payload) {
		t.Fatalf("exact read err=%v", rerr)
	}
	var one [1]byte
	if n, e := rc.Read(one[:]); n != 0 || e != io.EOF {
		t.Fatalf("read after EOF = %d,%v", n, e)
	}
	_ = rc.Close()
}

func TestCompressedBlobStoreCorruptTrailerAndLegacyVersion(t *testing.T) {
	inner := &spyCompressInner{}
	c, err := NewCompressedBlobStore(inner, compressCfg(5, 1), t.TempDir())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	payload := []byte(strings.Repeat("trailer-check-", 500))
	if err := c.PutBlob("t", bytes.NewReader(payload)); err != nil {
		t.Fatalf("put: %v", err)
	}
	corrupt := append([]byte(nil), inner.stored...)
	corrupt[len(corrupt)-1] ^= 0xff
	inner.stored = corrupt
	rc, err := c.GetBlob("t")
	if err == nil {
		_, rerr := io.ReadAll(rc)
		_ = rc.Close()
		if rerr == nil || !errors.Is(rerr, syscall.EBADMSG) {
			t.Fatalf("corrupt trailer err = %v, want EBADMSG", rerr)
		}
	}

	old := encodeCompressionHeader(compressionCodecRaw, 1)
	old[4] = 99
	inner.stored = append(old[:], []byte("legacy-next")...)
	rc, err = c.GetBlob("legacy-version")
	if err != nil {
		t.Fatalf("legacy version open: %v", err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(got) != string(old[:])+"legacy-next" {
		t.Fatalf("legacy version bytes = %q", got)
	}
}

func TestCompressedBlobStoreInvalidConstruction(t *testing.T) {
	inner := &spyCompressInner{}
	if _, err := NewCompressedBlobStore(nil, compressCfg(5, 1), ""); err == nil {
		t.Fatal("nil inner must fail")
	}
	bad := compressCfg(5, 1)
	bad.Compression = "none"
	if _, err := NewCompressedBlobStore(inner, bad, ""); err == nil {
		t.Fatal("none codec must fail constructor")
	}
	bad = compressCfg(0, 1)
	if _, err := NewCompressedBlobStore(inner, bad, ""); err == nil {
		t.Fatal("invalid level must fail")
	}
	bad = compressCfg(5, 0)
	if _, err := NewCompressedBlobStore(inner, bad, ""); err == nil {
		t.Fatal("invalid min size must fail")
	}
}
