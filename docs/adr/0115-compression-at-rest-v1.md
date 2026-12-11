# 0115-compression-at-rest-v1

## Status
Proposed

## Confidence
Low

## Context
Blob bytes are stored verbatim on every backend. Text, logs, JSON, and many
backup payloads compress well; storing them raw wastes capacity and amplifies
rebuild/shed traffic. Compression should be a storage-layer concern, invisible
to clients and to the content-addressing contract.

## Decision
- Configurable Codec: The storage layer SHALL read `[storage] compression` (`none` or `gzip`, default `none`), an optional level, and a minimum object size.
- Transparent Read: Reads SHALL return the original plaintext for compressed and uncompressed objects alike; existing blobs remain readable without migration.
- Integrity on Plaintext: Content addressing and verify-on-read SHALL operate on the plaintext SHA-256, not the compressed bytes.
- Composition and Capabilities: Compression SHALL sit below encryption and SHALL forward optional wrapped-store capabilities used by durability and presence checks.
- No Expansion: The wrapper SHALL store raw bytes when compression does not reduce size beyond the header, so incompressible objects never grow materially.
- Invalid Values Refused: Unknown codecs, out-of-range levels, and non-positive thresholds SHALL fail at load.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1426
- PR: 
- Spec: `openspec/changes/compression-at-rest-v1/`
- Blog: 

