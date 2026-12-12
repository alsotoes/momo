package momofs

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/storage"
)

func newSpoolFS(t *testing.T) (*FS, string, func()) {
	t.Helper()
	store, err := storage.NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewCASStore: %v", err)
	}
	dir := t.TempDir()
	return New(store, WithSpoolDir(dir)), dir, func() { _ = store.Close() }
}

func TestCreateRemovesSpoolOnSuccess(t *testing.T) {
	fs, dir, done := newSpoolFS(t)
	defer done()

	if _, _, err := fs.Create("/a.txt", 0o644, strings.NewReader("hello")); err != nil {
		t.Fatalf("Create: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("spool dir not empty: %v", entries)
	}
}

func TestCreateRemovesSpoolOnOversize(t *testing.T) {
	fs, dir, done := newSpoolFS(t)
	defer done()
	fs.maxObjectSize = 4

	_, _, err := fs.Create("/big", 0o644, strings.NewReader("12345"))
	if !errors.Is(err, syscall.EFBIG) {
		t.Fatalf("err = %v, want EFBIG", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("spool dir not empty after oversize: %v", entries)
	}
}

func TestCreateRemovesSpoolOnReadError(t *testing.T) {
	fs, dir, done := newSpoolFS(t)
	defer done()

	_, _, err := fs.Create("/broken", 0o644, &failingReader{})
	if err == nil {
		t.Fatal("expected read error")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("spool dir not empty after read error: %v", entries)
	}
}

func TestNewSweepsStaleSpools(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, fuseSpoolPrefix+"stale"+fuseSpoolSuffix)
	fresh := filepath.Join(dir, fuseSpoolPrefix+"fresh"+fuseSpoolSuffix)
	other := filepath.Join(dir, "keep.txt")
	for _, p := range []string{stale, fresh, other} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	old := time.Now().Add(-2 * fuseSpoolMaxAge)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatalf("chtimes: %v", err)
	}

	store, err := storage.NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer func() { _ = store.Close() }()
	_ = New(store, WithSpoolDir(dir))

	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale spool not removed: %v", err)
	}
	for _, p := range []string{fresh, other} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s removed: %v", p, err)
		}
	}
}

type failingReader struct{}

func (failingReader) Read(p []byte) (int, error) {
	return 0, io.ErrUnexpectedEOF
}

func TestWithSpoolDirEmptyIsIgnored(t *testing.T) {
	store, err := storage.NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewCASStore: %v", err)
	}
	defer func() { _ = store.Close() }()
	fs := New(store, WithSpoolDir(""))
	if fs.sweepSpool {
		t.Fatal("empty spool dir should not enable sweeping")
	}
}

func TestSweepIgnoresMissingDirDirsAndUnrelatedFiles(t *testing.T) {
	sweepStaleSpools(filepath.Join(t.TempDir(), "missing"), time.Now())

	dir := t.TempDir()
	spoolDir := filepath.Join(dir, fuseSpoolPrefix+"dir"+fuseSpoolSuffix)
	if err := os.Mkdir(spoolDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	unrelated := filepath.Join(dir, fuseSpoolPrefix+"no-suffix")
	if err := os.WriteFile(unrelated, []byte("x"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	sweepStaleSpools(dir, time.Now())
	for _, p := range []string{spoolDir, unrelated} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s removed: %v", p, err)
		}
	}
}

func TestCreateFailsWhenSpoolDirIsAFile(t *testing.T) {
	store, err := storage.NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewCASStore: %v", err)
	}
	defer func() { _ = store.Close() }()

	spoolPath := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(spoolPath, []byte("x"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	fs := New(store, WithSpoolDir(spoolPath))
	if _, _, err := fs.Create("/a", 0o644, strings.NewReader("data")); err == nil {
		t.Fatal("expected spool directory error")
	}
}

func TestCreateLargeStream(t *testing.T) {
	fs, dir, done := newSpoolFS(t)
	defer done()
	fs.maxObjectSize = 4 << 20
	data := bytes.Repeat([]byte("a"), 3<<20)

	size, hash, err := fs.Create("/large.bin", 0o644, bytes.NewReader(data))
	if err != nil {
		t.Fatalf("Create large: %v", err)
	}
	if size != int64(len(data)) || hash == "" {
		t.Fatalf("size=%d hash=%q", size, hash)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("spool dir not empty: %v", entries)
	}
}

type failingPutStore struct{ storage.Store }

func (failingPutStore) Put(string, string, int64, string, io.Reader) error {
	return syscall.ENOSPC
}

func TestCreateRemovesSpoolOnStoreFailure(t *testing.T) {
	real, err := storage.NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewCASStore: %v", err)
	}
	defer func() { _ = real.Close() }()
	dir := t.TempDir()
	fs := New(failingPutStore{Store: real}, WithSpoolDir(dir))

	if _, _, err := fs.Create("/a", 0o644, strings.NewReader("data")); !errors.Is(err, syscall.ENOSPC) {
		t.Fatalf("err = %v, want ENOSPC", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("spool dir not empty after store failure: %v", entries)
	}
}
