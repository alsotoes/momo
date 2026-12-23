# MomoFS Symlinks and Extended Attributes

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1634

Support POSIX symlinks and extended attributes in the momofs core and its FUSE
adapter with bounded, validated manifest metadata.

## ADDED Requirements

### Requirement: Symlinks

`FS.Symlink` SHALL create a manifest symlink entry (target <= 4096 bytes, no
NUL) and `FS.Readlink` SHALL return its target; dangling targets are allowed
and the FUSE adapter SHALL expose them through Symlink/Readlink so the kernel
resolves them.

#### Scenario: Symlink survives rename and reopen

**Given** a symlink created under /dir
**When** it is renamed and the FS is reopened over the same store
**Then** Readlink returns the original target

#### Scenario: Readlink rejects non-symlinks

**Given** a directory entry
**When** Readlink is called on it
**Then** it fails with EINVAL

### Requirement: Extended attributes

`SetXattr`/`GetXattr`/`ListXattr`/`RemoveXattr` SHALL store bounded
attributes on manifest entries using Linux namespace prefixes and the
XATTR_CREATE/XATTR_REPLACE flags; missing attributes SHALL fail with ENODATA
and bounds violations with EFBIG.

#### Scenario: Flag semantics

**Given** an existing user.tag attribute
**When** SetXattr uses XATTR_CREATE
**Then** it fails with EEXIST; XATTR_REPLACE on a missing name fails ENODATA

#### Scenario: FUSE short buffer

**Given** a value longer than the destination buffer
**When** the FUSE Getxattr adapter runs
**Then** it returns ERANGE
