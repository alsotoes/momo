# 0175-localblob-writer-pool-v1

## Status
Proposed

## Confidence
Low

## Context
`LocalBlobStore.PutBlob` allocated a fresh 64 KiB `bufio.Writer` per object,
creating avoidable garbage on small-object writes.

## Decision
- Pooled buffered writer: `LocalBlobStore.PutBlob` SHALL borrow a pooled 64 KiB `bufio.Writer`, reset it to the temp file, and always return it to the pool reset to `io.Discard` on success and copy/flush errors.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1558
- PR: 
- Spec: `openspec/changes/localblob-writer-pool-v1/`
- Blog: 

