---
title: "Symlinks and Xattrs in a Content-Addressed Filesystem"
date: "2026-12-23T18:25:00Z"
draft: false
post_type: architecture
tags:
  - momofs
  - fuse
  - posix
categories:
  - momofs
summary: "Add POSIX symlinks and extended attributes to momofs by carrying them in the parent directory manifest entry, with bounded validation, Linux xattr namespaces, and go-fuse Symlink/Readlink/xattr node adapters."
artifacts: [{type: spec, path: openspec/changes/momofs-symlink-xattr-v1}, {type: issue, id: "1634"}]
related: ["022-momofs-posix-core", "023-momofs-fuse-transport"]
difficulty: "intermediate"
pattern: "metadata-in-parent-manifest"
teaches:
  - "Why symlink targets and xattrs belong in the directory manifest entry"
  - "How to bound xattr names, values and counts before they reach storage"
  - "Why symlink traversal is left to the kernel"
---

Momofs is a POSIX filesystem over content-addressed storage: directories are
JSON manifests, files are CAS blobs, rename is a manifest rewrite. Symlinks and
extended attributes were the two common POSIX operations with no home in that
model. They have one now, and the interesting part is not the go-fuse wiring —
it is where the data lives.

## Where a Symlink Lives

A symlink has no content blob. It has a name, a type, permissions (always 777
on Linux), a timestamp, and a target string. That is exactly the shape of a
directory manifest entry — the same structure that already carries mode, uid,
gid, size and mtime for files and directories. So `EntrySymlink` is a third
entry type with a `Target` field (JSON `tg`, capped at 4096 bytes, NUL
rejected). Creating a symlink rewrites the parent manifest; renaming it moves
the entry like any other; deleting it drops the entry. Persistence across
restart is free because manifests are already content-addressed blobs.

The FS core deliberately does not follow links. `Readlink` returns the target
verbatim, even a dangling one — POSIX allows dangling symlinks, and the kernel
is the component that enforces traversal depth (`ELOOP`) and path resolution.
The FUSE adapter's `fuseSymlink` node implements `Readlink`, so the kernel
resolves `open`/`stat` through the usual FUSE lookup-readlink-lookup dance.
The only FS-side change outside the new methods was fixing `nodeFor` to switch
on `S_IFMT` instead of raw type bits — the naive `mode & S_IFLNK != 0` test
also matched `S_IFREG` because the type bits overlap without the mask.

## Xattrs as Bounded Entry Metadata

Extended attributes follow the same pattern: `Entry.Xattrs` is a JSON map stored
in the parent manifest entry. That makes set/get/list/remove atomic with the
entry, moves with rename, and survives restart without a second store. The
trade-off is honest and documented: xattrs are per manifest entry, so a
hardlink clones them at link time and later updates apply to the named entry
only.

The validation is strict because xattrs are user-supplied bytes entering the
manifest:

- names must be non-empty, <= 255 bytes, NUL-free, and use a Linux namespace
  prefix (`user.`, `trusted.`, `security.`, `system.`) — unknown namespaces
  fail `ENOTSUP`, malformed names `EINVAL`;
- values are capped at 4096 bytes, entries at 64 attributes and 16 KiB of
  names plus values — over the caps fails `EFBIG`;
- `SetXattr` honors `XATTR_CREATE` (`EEXIST` when present) and `XATTR_REPLACE`
  (`ENODATA` when absent); missing attributes report `ENODATA`; the mount root
  has no manifest entry and answers `ENOTSUP`.

On the FUSE side the xattr methods are one small delegation layer shared by
dir, file and symlink nodes: `Getxattr` and `Listxattr` return `ERANGE` when
the caller's buffer is too small, and `Listxattr` packs NUL-terminated sorted
names exactly as Linux expects.

## Visibility and Limits

Symlink entries and xattrs are manifest metadata, so S3 and native object
listings do not surface them — the same boundary that already hides directories
from the object namespace. Hardlinking a symlink creates a second name for the
link (no blob); hardlinking a file clones its attributes. `git`-style tools
that rely on symlinks and `user.*` xattrs now work through a momo mount, and
everything new is covered by core tests and FUSE-node tests that run without a
kernel mount.

The pattern is worth keeping in mind: when a filesystem's metadata is already a
per-entry record, new POSIX features usually want to be fields on that record,
not a new subsystem. Bounds and namespaces do the security work; the kernel
does the path work.

## References / Dig deeper

- Specification: `openspec/changes/momofs-symlink-xattr-v1/`
- Sibling posts: [MomoFS POSIX Core](/blog/posts/022-momofs-posix-core/), [MomoFS FUSE Transport](/blog/posts/023-momofs-fuse-transport/)
- Docs: `docs/momofs/MOUNT_USER_GUIDE.md`, `docs/momofs/LIMITATIONS.md`
- Code: `src/momofs/momofs.go`, `src/momofs/xattr_symlink.go`, `src/momofs/fuse.go`, `src/momofs/fuse_xattr.go`
- Tracking issue: https://github.com/alsotoes/momo/issues/1634
