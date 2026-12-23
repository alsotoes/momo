# 0202-momofs-symlink-xattr-v1

## Status
Accepted

## Confidence
High

## Context
Momofs had directories, files, rename and hardlinks, but no POSIX symlinks or
extended attributes: `go-fuse` node interfaces for Symlink/Readlink and
xattr were not implemented and manifest entries carried only mode/uid/gid/size/
mtime.

## Decision
- Symlinks: `FS.Symlink` SHALL create a manifest symlink entry (target <= 4096 bytes, no NUL) and `FS.Readlink` SHALL return its target; dangling targets are allowed and the FUSE adapter SHALL expose them through Symlink/Readlink so the kernel resolves them.
- Extended attributes: `SetXattr`/`GetXattr`/`ListXattr`/`RemoveXattr` SHALL store bounded attributes on manifest entries using Linux namespace prefixes and the XATTR_CREATE/XATTR_REPLACE flags; missing attributes SHALL fail with ENODATA and bounds violations with EFBIG.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/117-symlinks-and-xattrs-in-cas-momofs.md

## References
- Issue: #1634
- PR: #1686
- Spec: `openspec/changes/momofs-symlink-xattr-v1/`
- Blog: docs/blog/posts/117-symlinks-and-xattrs-in-cas-momofs.md

