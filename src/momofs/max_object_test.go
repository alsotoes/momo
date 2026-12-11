package momofs

import (
	"errors"
	"strings"
	"syscall"
	"testing"

	"github.com/alsotoes/momo/src/common"
)

func TestDefaultMaxObjectSize(t *testing.T) {
	fs, store := newTestFS(t)
	defer func() { _ = store.Close() }()
	if fs.maxObjectSize != common.DefaultMaxObjectSize {
		t.Fatalf("default max = %d", fs.maxObjectSize)
	}
}

func TestWithMaxObjectSizeRejectsOversize(t *testing.T) {
	fs, store := newTestFS(t, WithMaxObjectSize(4))
	defer func() { _ = store.Close() }()

	if _, _, err := fs.Create("/small", 0o644, strings.NewReader("1234")); err != nil {
		t.Fatalf("at-limit create: %v", err)
	}
	_, _, err := fs.Create("/big", 0o644, strings.NewReader("12345"))
	if !errors.Is(err, syscall.EFBIG) {
		t.Fatalf("oversize create err = %v, want EFBIG", err)
	}
}
