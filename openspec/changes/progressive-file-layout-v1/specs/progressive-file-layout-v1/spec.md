# Progressive File Layout and Large-Object Striping

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1463

Allow objects to adopt a layout suited to their size and read striped objects transparently in parallel.

## ADDED Requirements

### Requirement: Layout Descriptor

Object metadata SHALL record a versioned layout descriptor (inline, single-blob, or striped with stripe size, part count, and placement) when layout changes are enabled.

#### Scenario: Whole-blob default
**Given** progressive layout is disabled
**When** an object is written
**Then** its layout remains single-blob and reads/writes match current behavior

#### Scenario: Threshold crossing
**Given** striping is enabled with a configured size threshold
**When** an object grows beyond that threshold on a supported write path
**Then** metadata records the striped layout and readers can fetch its parts

### Requirement: Transparent Multi-Part Reads

Readers SHALL verify and reassemble striped objects transparently through S3/native/FUSE APIs, with bounded streaming memory and explicit errors for missing/corrupt parts.

#### Scenario: Parallel striped read
**Given** a striped object with parts on multiple nodes
**When** a reader fetches it
**Then** parts are read in parallel, verified, and returned byte-identical to the source

#### Scenario: Missing part
**Given** a striped object with an unavailable part below the recoverable threshold
**When** a read occurs
**Then** the read fails with an explicit mapped POSIX/S3 error and repair is eligible

### Requirement: Placement and Compatibility Safety

Enabling striping SHALL require placement consistency/fingerprint validation and SHALL refuse mixed/layout-unknown reads rather than misassembling bytes.

#### Scenario: Mismatched placement fingerprint
**Given** nodes disagree on placement identity
**When** a striped object write/read is attempted
**Then** the operation fails closed with an explicit error

#### Scenario: Mixed-version reader
**Given** a node that does not understand the layout descriptor
**When** it encounters a striped object
**Then** it returns a clear unsupported error and does not treat parts as a whole blob

### Requirement: Repair and Lifecycle Integration

Striped object parts SHALL be covered by checksums, scrub, rebuild, GC, version records, and bounded recovery QoS.

#### Scenario: Corrupt part repaired
**Given** one striped part fails checksum verification
**When** scrub/rebuild runs with a healthy source
**Then** the part is restored within recovery budgets and the object verifies again
