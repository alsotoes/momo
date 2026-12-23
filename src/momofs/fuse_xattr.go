package momofs

import (
	"context"
	"syscall"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
)

// ---- symlink node ----------------------------------------------------------

// fuseSymlink implements the go-fuse fs node for a symbolic link (#1634).
type fuseSymlink struct {
	fs.Inode
	root *fuseRoot
	path string
}

var (
	_ fs.NodeGetattrer     = (*fuseSymlink)(nil)
	_ fs.NodeReadlinker    = (*fuseSymlink)(nil)
	_ fs.NodeGetxattrer    = (*fuseSymlink)(nil)
	_ fs.NodeSetxattrer    = (*fuseSymlink)(nil)
	_ fs.NodeListxattrer   = (*fuseSymlink)(nil)
	_ fs.NodeRemovexattrer = (*fuseSymlink)(nil)

	_ fs.NodeSymlinker     = (*fuseDir)(nil)
	_ fs.NodeGetxattrer    = (*fuseDir)(nil)
	_ fs.NodeSetxattrer    = (*fuseDir)(nil)
	_ fs.NodeListxattrer   = (*fuseDir)(nil)
	_ fs.NodeRemovexattrer = (*fuseDir)(nil)

	_ fs.NodeGetxattrer    = (*fuseFile)(nil)
	_ fs.NodeSetxattrer    = (*fuseFile)(nil)
	_ fs.NodeListxattrer   = (*fuseFile)(nil)
	_ fs.NodeRemovexattrer = (*fuseFile)(nil)
)

// Getattr fills the FUSE attribute structure for the symlink.
func (s *fuseSymlink) Getattr(ctx context.Context, _ fs.FileHandle, out *fuse.AttrOut) (errno syscall.Errno) {
	defer fuseRecover(&errno)
	e, err := s.root.core.Lookup(s.path)
	if err != nil {
		return toFuseErr(s.path, err)
	}
	s.root.attrFromEntry(e, &out.Attr)
	return 0
}

// Readlink returns the symlink target.
func (s *fuseSymlink) Readlink(ctx context.Context) (target []byte, errno syscall.Errno) {
	defer fuseRecover(&errno)
	t, err := s.root.core.Readlink(s.path)
	if err != nil {
		return nil, toFuseErr(s.path, err)
	}
	return []byte(t), 0
}

// Symlink creates a symbolic link in the directory.
func (d *fuseDir) Symlink(ctx context.Context, target, name string, out *fuse.EntryOut) (ch *fs.Inode, errno syscall.Errno) {
	defer fuseRecover(&errno)
	p := joinPath(d.path, name)
	if err := d.root.core.Symlink(target, p); err != nil {
		return nil, toFuseErr(p, err)
	}
	ch, errno = d.root.nodeFor(ctx, &d.Inode, p, fuse.S_IFLNK|0o777)
	if errno != 0 {
		return nil, errno
	}
	e, err := d.root.core.Lookup(p)
	if err != nil {
		return nil, toFuseErr(p, err)
	}
	d.root.attrFromEntry(e, &out.Attr)
	return ch, 0
}

// ---- xattr delegation ------------------------------------------------------

// xattrGet resolves one attribute for a node path, returning ERANGE when dest
// is too small for the value.
func xattrGet(root *fuseRoot, p, attr string, dest []byte) (uint32, syscall.Errno) {
	val, err := root.core.GetXattr(p, attr)
	if err != nil {
		return 0, toFuseErr(p, err)
	}
	if len(dest) < len(val) {
		return 0, syscall.ERANGE
	}
	copy(dest, val)
	return uint32(len(val)), 0
}

// xattrSet stores an attribute for a node path.
func xattrSet(root *fuseRoot, p, attr string, data []byte, flags uint32) syscall.Errno {
	if err := root.core.SetXattr(p, attr, data, int(flags)); err != nil {
		return toFuseErr(p, err)
	}
	return 0
}

// xattrList writes NUL-terminated attribute names into dest, returning ERANGE
// when dest is too small.
func xattrList(root *fuseRoot, p string, dest []byte) (uint32, syscall.Errno) {
	names, err := root.core.ListXattr(p)
	if err != nil {
		return 0, toFuseErr(p, err)
	}
	need := 0
	for _, n := range names {
		need += len(n) + 1
	}
	if len(dest) < need {
		return 0, syscall.ERANGE
	}
	off := 0
	for _, n := range names {
		off += copy(dest[off:], n)
		dest[off] = 0
		off++
	}
	return uint32(need), 0
}

// xattrRemove deletes an attribute for a node path.
func xattrRemove(root *fuseRoot, p, attr string) syscall.Errno {
	if err := root.core.RemoveXattr(p, attr); err != nil {
		return toFuseErr(p, err)
	}
	return 0
}

// Getxattr reads an extended attribute on the directory.
func (d *fuseDir) Getxattr(ctx context.Context, attr string, dest []byte) (sz uint32, errno syscall.Errno) {
	defer fuseRecover(&errno)
	return xattrGet(d.root, d.path, attr, dest)
}

// Setxattr sets an extended attribute on the directory.
func (d *fuseDir) Setxattr(ctx context.Context, attr string, data []byte, flags uint32) (errno syscall.Errno) {
	defer fuseRecover(&errno)
	return xattrSet(d.root, d.path, attr, data, flags)
}

// Listxattr lists the directory's attribute names.
func (d *fuseDir) Listxattr(ctx context.Context, dest []byte) (sz uint32, errno syscall.Errno) {
	defer fuseRecover(&errno)
	return xattrList(d.root, d.path, dest)
}

// Removexattr deletes an attribute from the directory.
func (d *fuseDir) Removexattr(ctx context.Context, attr string) (errno syscall.Errno) {
	defer fuseRecover(&errno)
	return xattrRemove(d.root, d.path, attr)
}

// Getxattr reads an extended attribute on the file.
func (f *fuseFile) Getxattr(ctx context.Context, attr string, dest []byte) (sz uint32, errno syscall.Errno) {
	defer fuseRecover(&errno)
	return xattrGet(f.root, f.path, attr, dest)
}

// Setxattr sets an extended attribute on the file.
func (f *fuseFile) Setxattr(ctx context.Context, attr string, data []byte, flags uint32) (errno syscall.Errno) {
	defer fuseRecover(&errno)
	return xattrSet(f.root, f.path, attr, data, flags)
}

// Listxattr lists the file's attribute names.
func (f *fuseFile) Listxattr(ctx context.Context, dest []byte) (sz uint32, errno syscall.Errno) {
	defer fuseRecover(&errno)
	return xattrList(f.root, f.path, dest)
}

// Removexattr deletes an attribute from the file.
func (f *fuseFile) Removexattr(ctx context.Context, attr string) (errno syscall.Errno) {
	defer fuseRecover(&errno)
	return xattrRemove(f.root, f.path, attr)
}

// Getxattr reads an extended attribute on the symlink.
func (s *fuseSymlink) Getxattr(ctx context.Context, attr string, dest []byte) (sz uint32, errno syscall.Errno) {
	defer fuseRecover(&errno)
	return xattrGet(s.root, s.path, attr, dest)
}

// Setxattr sets an extended attribute on the symlink.
func (s *fuseSymlink) Setxattr(ctx context.Context, attr string, data []byte, flags uint32) (errno syscall.Errno) {
	defer fuseRecover(&errno)
	return xattrSet(s.root, s.path, attr, data, flags)
}

// Listxattr lists the symlink's attribute names.
func (s *fuseSymlink) Listxattr(ctx context.Context, dest []byte) (sz uint32, errno syscall.Errno) {
	defer fuseRecover(&errno)
	return xattrList(s.root, s.path, dest)
}

// Removexattr deletes an attribute from the symlink.
func (s *fuseSymlink) Removexattr(ctx context.Context, attr string) (errno syscall.Errno) {
	defer fuseRecover(&errno)
	return xattrRemove(s.root, s.path, attr)
}
