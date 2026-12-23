---
github_issue_id: 1634
github_issue_url: https://github.com/alsotoes/momo/issues/1634
github_issue_title: "feat(momofs): add FUSE symlink and extended attribute (xattr) support"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:medium, design, FUSE, momofs]
github_pr_id: 1686
---
# Change: MomoFS Symlinks and Extended Attributes

**PR:** https://github.com/alsotoes/momo/pull/1686

**Related Issues:** https://github.com/alsotoes/momo/issues/1634

## Why

Momofs had directories, files, rename and hardlinks, but no POSIX symlinks or
extended attributes: `go-fuse` node interfaces for Symlink/Readlink and
xattr were not implemented and manifest entries carried only mode/uid/gid/size/
mtime.

## What Changes

- `EntrySymlink` entry type with `Target` (JSON `tg`, <= 4096 bytes) and
  `Entry.Xattrs` (JSON `xa`), stored in the parent directory manifest so they
  persist across restarts and move with rename.
- Core APIs: `FS.Symlink`, `FS.Readlink`, `FS.GetXattr`, `FS.SetXattr`,
  `FS.ListXattr`, `FS.RemoveXattr`. Bounds: Linux namespace prefix
  (`user.`/`trusted.`/`security.`/`system.`), name <= 255, value <= 4096,
  <= 64 attrs, <= 16 KiB total; errors `EINVAL`/`ENOTSUP`/`ENODATA`/`EEXIST`/
  `EFBIG`; root xattrs `ENOTSUP`.
- Hardlinks accept symlink targets and clone xattrs at link time (later xattr
  updates are per-name); symlinks carry no blob.
- FUSE: `fuseSymlink` node (Getattr/Readlink), `fuseDir.Symlink`, xattr methods
  on dir/file/symlink nodes with `ERANGE` on short buffers; `nodeFor` selects
  nodes by `S_IFMT`; Lookup/Readdir/Link report symlink mode and size.
- Tests: symlink round-trip/rename/hardlink/reopen/validation, xattr
  lifecycle/flags/bounds/clone/reopen, FUSE node adapter tests without mount.
- Docs: MOUNT_USER_GUIDE.md, LIMITATIONS.md.

## Non-Goals

- FS core does not follow symlinks server-side (kernel resolves via Readlink);
  xattrs are per manifest entry, not shared across hardlinks after link time;
  S3/native listings do not expose symlink/xattr entries.
