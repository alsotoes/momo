package momofs

import (
	"fmt"
	"sort"
	"strings"
	"syscall"
	"time"
)

// Symlink and extended-attribute bounds (#1634).
const (
	// MaxSymlinkTargetLen bounds a symlink target in bytes.
	MaxSymlinkTargetLen = 4096
	// MaxXattrNameLen bounds one extended attribute name in bytes.
	MaxXattrNameLen = 255
	// MaxXattrValueLen bounds one extended attribute value in bytes.
	MaxXattrValueLen = 4096
	// MaxXattrCount bounds the number of extended attributes per entry.
	MaxXattrCount = 64
	// MaxXattrTotalBytes bounds the summed names and values per entry.
	MaxXattrTotalBytes = 16384
)

// Extended attribute flags mirroring Linux setxattr(2).
const (
	XattrCreate  = 1
	XattrReplace = 2
)

// xattrNamespaces are the Linux extended-attribute namespaces allowed here.
var xattrNamespaces = []string{"user.", "trusted.", "security.", "system."}

// validateXattrName enforces the length bound, NUL check and a known namespace
// prefix (EINVAL for malformed names, ENOTSUP for other namespaces).
func validateXattrName(name string) error {
	if name == "" || len(name) > MaxXattrNameLen || strings.ContainsRune(name, 0) {
		return fmt.Errorf("momofs: invalid xattr name: %w", syscall.EINVAL)
	}
	for _, ns := range xattrNamespaces {
		if strings.HasPrefix(name, ns) && len(name) > len(ns) {
			return nil
		}
	}
	return fmt.Errorf("momofs: unsupported xattr namespace in %q: %w", name, syscall.ENOTSUP)
}

// cloneXattrs copies an attribute map so entries never share mutable maps.
func cloneXattrs(in map[string][]byte) map[string][]byte {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string][]byte, len(in))
	for k, v := range in {
		out[k] = append([]byte(nil), v...)
	}
	return out
}

// Symlink creates a symbolic link at linkPath whose target may be absolute,
// relative, or dangling; traversal limits (ELOOP) are enforced by the kernel.
func (f *FS) Symlink(target, linkPath string) error {
	if target == "" || len(target) > MaxSymlinkTargetLen || strings.ContainsRune(target, 0) {
		return fmt.Errorf("momofs: invalid symlink target: %w", syscall.EINVAL)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	p, err := normalizePath(linkPath)
	if err != nil {
		return err
	}
	if p == "/" {
		return fmt.Errorf("momofs: root exists: %w", syscall.EEXIST)
	}
	parent, base := parentBase(p)
	pm, err := f.readManifest(parent)
	if err != nil {
		return err
	}
	if findEntry(pm, base) != nil {
		return fmt.Errorf("momofs: entry exists %q: %w", p, syscall.EEXIST)
	}
	pm.Entries = append(pm.Entries, &Entry{
		Name: base, Type: EntrySymlink, Mode: 0o777,
		MTime: time.Now().UnixNano(), Target: target,
	})
	if err := f.writeManifest(parent, pm); err != nil {
		return err
	}
	delete(f.cached, p)
	return nil
}

// Readlink returns the target of the symlink at p (EINVAL when p is not a
// symlink).
func (f *FS) Readlink(p string) (string, error) {
	e, err := f.Lookup(p)
	if err != nil {
		return "", err
	}
	if e.Type != EntrySymlink {
		return "", fmt.Errorf("momofs: not a symlink %q: %w", p, syscall.EINVAL)
	}
	return e.Target, nil
}

// xattrEntryLocked resolves p to its manifest entry. The caller holds f.mu.
// The root has no manifest entry, so its xattrs report ENOTSUP.
func (f *FS) xattrEntryLocked(p string) (normP string, e *Entry, parent string, m *dirManifest, err error) {
	normP, err = normalizePath(p)
	if err != nil {
		return "", nil, "", nil, err
	}
	if normP == "/" {
		return "", nil, "", nil, fmt.Errorf("momofs: root xattrs are not supported: %w", syscall.ENOTSUP)
	}
	parent, base := parentBase(normP)
	m, err = f.readManifest(parent)
	if err != nil {
		return "", nil, "", nil, err
	}
	e = findEntry(m, base)
	if e == nil {
		return "", nil, "", nil, fmt.Errorf("momofs: no such entry %q: %w", normP, syscall.ENOENT)
	}
	return normP, e, parent, m, nil
}

// GetXattr returns a copy of the named attribute, or ENODATA when absent.
func (f *FS) GetXattr(p, name string) ([]byte, error) {
	if err := validateXattrName(name); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	_, e, _, _, err := f.xattrEntryLocked(p)
	if err != nil {
		return nil, err
	}
	v, ok := e.Xattrs[name]
	if !ok {
		return nil, fmt.Errorf("momofs: no xattr %q on %q: %w", name, p, syscall.ENODATA)
	}
	return append([]byte(nil), v...), nil
}

// ListXattr returns the sorted attribute names on p.
func (f *FS) ListXattr(p string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, e, _, _, err := f.xattrEntryLocked(p)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(e.Xattrs))
	for k := range e.Xattrs {
		names = append(names, k)
	}
	sort.Strings(names)
	return names, nil
}

// SetXattr sets the named attribute on p. flags is 0 (create or replace),
// XattrCreate (fail EEXIST when present) or XattrReplace (fail ENODATA when
// absent). Bounds: value <= 4096 bytes, <= 64 attrs, total names+values <=
// 16 KiB (EFBIG).
func (f *FS) SetXattr(p, name string, value []byte, flags int) error {
	if err := validateXattrName(name); err != nil {
		return err
	}
	if len(value) > MaxXattrValueLen {
		return fmt.Errorf("momofs: xattr value exceeds %d bytes: %w", MaxXattrValueLen, syscall.EFBIG)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	normP, e, parent, m, err := f.xattrEntryLocked(p)
	if err != nil {
		return err
	}
	existing, exists := e.Xattrs[name]
	if flags&XattrCreate != 0 && exists {
		return fmt.Errorf("momofs: xattr %q exists on %q: %w", name, normP, syscall.EEXIST)
	}
	if flags&XattrReplace != 0 && !exists {
		return fmt.Errorf("momofs: no xattr %q on %q: %w", name, normP, syscall.ENODATA)
	}
	total := len(name) + len(value)
	for k, v := range e.Xattrs {
		if k != name {
			total += len(k) + len(v)
		}
	}
	if total > MaxXattrTotalBytes {
		return fmt.Errorf("momofs: xattr set on %q exceeds %d bytes: %w", normP, MaxXattrTotalBytes, syscall.EFBIG)
	}
	if !exists && len(e.Xattrs) >= MaxXattrCount {
		return fmt.Errorf("momofs: xattr count on %q exceeds %d: %w", normP, MaxXattrCount, syscall.EFBIG)
	}
	_ = existing
	if e.Xattrs == nil {
		e.Xattrs = make(map[string][]byte)
	}
	e.Xattrs[name] = append([]byte(nil), value...)
	if err := f.writeManifest(parent, m); err != nil {
		return err
	}
	delete(f.cached, normP)
	return nil
}

// RemoveXattr deletes the named attribute from p (ENODATA when absent).
func (f *FS) RemoveXattr(p, name string) error {
	if err := validateXattrName(name); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	normP, e, parent, m, err := f.xattrEntryLocked(p)
	if err != nil {
		return err
	}
	if _, ok := e.Xattrs[name]; !ok {
		return fmt.Errorf("momofs: no xattr %q on %q: %w", name, normP, syscall.ENODATA)
	}
	delete(e.Xattrs, name)
	if err := f.writeManifest(parent, m); err != nil {
		return err
	}
	delete(f.cached, normP)
	return nil
}
