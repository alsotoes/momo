package momofs

import (
	"context"
	"errors"
	"strings"
	"syscall"
	"testing"

	"github.com/hanwen/go-fuse/v2/fuse"
)

// mustSymlink creates a symlink or fails the test.
func mustSymlink(t *testing.T, fs *FS, target, link string) {
	t.Helper()
	if err := fs.Symlink(target, link); err != nil {
		t.Fatalf("Symlink(%q, %q): %v", target, link, err)
	}
}

// mustReadlink reads a symlink or fails the test.
func mustReadlink(t *testing.T, fs *FS, link, want string) {
	t.Helper()
	got, err := fs.Readlink(link)
	if err != nil || got != want {
		t.Fatalf("Readlink(%q) = %q, %v; want %q", link, got, err, want)
	}
}

// TestSymlinkCoreRoundTrip pins #1634: symlink create/readlink/rename and a
// dangling target is legal POSIX.
func TestSymlinkCoreRoundTrip(t *testing.T) {
	fs, store := newTestFS(t)
	defer func() { _ = store.Close() }()
	if err := fs.Mkdir("/dir", DefaultDirMode); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	mustSymlink(t, fs, "/dir/does-not-exist", "/dir/link")
	mustReadlink(t, fs, "/dir/link", "/dir/does-not-exist")

	if err := fs.Rename("/dir/link", "/dir/moved"); err != nil {
		t.Fatalf("rename: %v", err)
	}
	mustReadlink(t, fs, "/dir/moved", "/dir/does-not-exist")
	mustReadlink(t, New(store), "/dir/moved", "/dir/does-not-exist")

	// Hardlink of a symlink creates a second name for the link.
	if err := fs.Link("/dir/moved", "/dir/alias"); err != nil {
		t.Fatalf("link symlink: %v", err)
	}
	mustReadlink(t, fs, "/dir/alias", "/dir/does-not-exist")
}

// TestSymlinkValidationAndRemove covers Readlink on a non-symlink, target
// validation, duplicates and removal (#1634).
func TestSymlinkValidationAndRemove(t *testing.T) {
	fs, store := newTestFS(t)
	defer func() { _ = store.Close() }()
	if err := fs.Mkdir("/dir", DefaultDirMode); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if _, err := fs.Readlink("/dir"); !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("readlink of dir err = %v, want EINVAL", err)
	}
	if err := fs.Symlink("", "/dir/empty"); !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("empty target err = %v, want EINVAL", err)
	}
	mustSymlink(t, fs, "x", "/dir/link")
	if err := fs.Symlink("x", "/dir/link"); !errors.Is(err, syscall.EEXIST) {
		t.Fatalf("duplicate symlink err = %v, want EEXIST", err)
	}
	if err := fs.Remove("/dir/link"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, err := fs.Readlink("/dir/link"); !errors.Is(err, syscall.ENOENT) {
		t.Fatalf("removed symlink err = %v, want ENOENT", err)
	}
}

// TestXattrCoreLifecycle pins #1634: set/get/list with XATTR_CREATE/REPLACE
// flag semantics.
func TestXattrCoreLifecycle(t *testing.T) {
	fs, store := newTestFS(t)
	defer func() { _ = store.Close() }()
	if _, _, err := fs.Create("/file", 0o644, strings.NewReader("data")); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := fs.SetXattr("/file", "user.tag", []byte("v1"), 0); err != nil {
		t.Fatalf("set: %v", err)
	}
	if err := fs.SetXattr("/file", "user.tag", []byte("v2"), XattrCreate); !errors.Is(err, syscall.EEXIST) {
		t.Fatalf("create flag on existing err = %v, want EEXIST", err)
	}
	if err := fs.SetXattr("/file", "user.tag", []byte("v2"), XattrReplace); err != nil {
		t.Fatalf("replace: %v", err)
	}
	val, err := fs.GetXattr("/file", "user.tag")
	if err != nil || string(val) != "v2" {
		t.Fatalf("get = %q err=%v", val, err)
	}
	names, err := fs.ListXattr("/file")
	if err != nil || len(names) != 1 || names[0] != "user.tag" {
		t.Fatalf("list = %v err=%v", names, err)
	}
}

// TestXattrHardlinkReopenAndRemove pins #1634: hardlink clones xattrs, xattrs
// survive reopen, and removal reports ENODATA on a second attempt.
func TestXattrHardlinkReopenAndRemove(t *testing.T) {
	fs, store := newTestFS(t)
	defer func() { _ = store.Close() }()
	if _, _, err := fs.Create("/file", 0o644, strings.NewReader("data")); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := fs.SetXattr("/file", "user.tag", []byte("v2"), 0); err != nil {
		t.Fatalf("set: %v", err)
	}
	if err := fs.Link("/file", "/hard"); err != nil {
		t.Fatalf("link: %v", err)
	}
	if v, err := fs.GetXattr("/hard", "user.tag"); err != nil || string(v) != "v2" {
		t.Fatalf("hardlink xattr = %q err=%v", v, err)
	}
	if v, err := New(store).GetXattr("/file", "user.tag"); err != nil || string(v) != "v2" {
		t.Fatalf("reopened get = %q err=%v", v, err)
	}
	if err := fs.RemoveXattr("/file", "user.tag"); err != nil {
		t.Fatalf("removexattr: %v", err)
	}
	if _, err := fs.GetXattr("/file", "user.tag"); !errors.Is(err, syscall.ENODATA) {
		t.Fatalf("get after remove err = %v, want ENODATA", err)
	}
}

// TestXattrBoundsAndNamespaces covers validation and the count/size caps (#1634).
func TestXattrBoundsAndNamespaces(t *testing.T) {
	fs, store := newTestFS(t)
	defer func() { _ = store.Close() }()
	if _, _, err := fs.Create("/file", 0o644, strings.NewReader("x")); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := fs.SetXattr("/file", "user.missing", []byte("x"), XattrReplace); !errors.Is(err, syscall.ENODATA) {
		t.Fatalf("replace flag on missing err = %v, want ENODATA", err)
	}
	if err := fs.SetXattr("/file", "bad\x00name", []byte("x"), 0); !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("NUL name err = %v", err)
	}
	if err := fs.SetXattr("/file", "other.ns", []byte("x"), 0); !errors.Is(err, syscall.ENOTSUP) {
		t.Fatalf("unknown namespace err = %v", err)
	}
	if err := fs.SetXattr("/file", "user.big", make([]byte, MaxXattrValueLen+1), 0); !errors.Is(err, syscall.EFBIG) {
		t.Fatalf("oversized value err = %v", err)
	}
	if err := fs.SetXattr("/", "user.root", []byte("x"), 0); !errors.Is(err, syscall.ENOTSUP) {
		t.Fatalf("root xattr err = %v", err)
	}
	if err := fs.RemoveXattr("/file", "user.none"); !errors.Is(err, syscall.ENODATA) {
		t.Fatalf("remove missing err = %v, want ENODATA", err)
	}
	for i := 0; i < MaxXattrCount; i++ {
		name := "user.k" + string(rune('a'+i%26)) + string(rune('a'+i/26))
		if err := fs.SetXattr("/file", name, []byte("v"), 0); err != nil {
			t.Fatalf("set %d: %v", i, err)
		}
	}
	if err := fs.SetXattr("/file", "user.overflow", []byte("v"), 0); !errors.Is(err, syscall.EFBIG) {
		t.Fatalf("count cap err = %v, want EFBIG", err)
	}
}

// TestFuseSymlinkNode exercises the go-fuse symlink adapters without a kernel
// mount (#1634).
func TestFuseSymlinkNode(t *testing.T) {
	dir, _ := newTestRoot(t)
	ctx := context.Background()

	var out fuse.EntryOut
	ch, errno := dir.Symlink(ctx, "target/file", "link", &out)
	if errno != 0 || ch == nil {
		t.Fatalf("Symlink errno=%v", errno)
	}
	if out.Mode&fuse.S_IFLNK == 0 || out.Size != uint64(len("target/file")) {
		t.Fatalf("symlink attr mode=%#o size=%d", out.Mode, out.Size)
	}
	sym, ok := ch.Operations().(*fuseSymlink)
	if !ok {
		t.Fatalf("expected *fuseSymlink, got %T", ch.Operations())
	}
	if target, re := sym.Readlink(ctx); re != 0 || string(target) != "target/file" {
		t.Fatalf("Readlink = %q errno=%v", target, re)
	}
	var lookupOut fuse.EntryOut
	looked, le := dir.Lookup(ctx, "link", &lookupOut)
	if le != 0 || looked == nil || lookupOut.Mode&fuse.S_IFLNK == 0 {
		t.Fatalf("Lookup symlink errno=%v mode=%#o", le, lookupOut.Mode)
	}
}

// TestFuseXattrNodes exercises the go-fuse xattr adapter methods on symlink and
// file nodes without a kernel mount (#1634).
func TestFuseXattrNodes(t *testing.T) {
	dir, _ := newTestRoot(t)
	ctx := context.Background()
	if _, _, err := dir.root.core.Create("/file", 0o644, strings.NewReader("f")); err != nil {
		t.Fatalf("create file: %v", err)
	}

	if err := dir.root.core.Symlink("/file", "/ln"); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	sym := &fuseSymlink{root: dir.root, path: "/ln"}
	file := &fuseFile{root: dir.root, path: "/file"}
	dest := make([]byte, 16)

	if e := sym.Setxattr(ctx, "user.link", []byte("yes"), 0); e != 0 {
		t.Fatalf("setxattr errno=%v", e)
	}
	if n, e := sym.Getxattr(ctx, "user.link", dest); e != 0 || string(dest[:n]) != "yes" {
		t.Fatalf("getxattr n=%d errno=%v", n, e)
	}
	if _, e := sym.Getxattr(ctx, "user.link", make([]byte, 1)); e != syscall.ERANGE {
		t.Fatalf("small dest errno=%v, want ERANGE", e)
	}
	list := make([]byte, 64)
	if n, e := file.Listxattr(ctx, list); e != 0 || n != 0 {
		t.Fatalf("empty listxattr n=%d errno=%v", n, e)
	}
	if e := file.Setxattr(ctx, "user.f", []byte("1"), 0); e != 0 {
		t.Fatalf("file setxattr errno=%v", e)
	}
	if n, e := file.Listxattr(ctx, list); e != 0 || !strings.Contains(string(list[:n]), "user.f\x00") {
		t.Fatalf("listxattr = %q errno=%v", list[:n], e)
	}
	if e := file.Removexattr(ctx, "user.f"); e != 0 {
		t.Fatalf("removexattr errno=%v", e)
	}
	if _, e := file.Getxattr(ctx, "user.f", dest); e != syscall.ENODATA {
		t.Fatalf("missing xattr errno=%v, want ENODATA", e)
	}
}
