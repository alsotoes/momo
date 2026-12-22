# 0169-scrub-depth-split-v1

## Status
Accepted

## Confidence
High

## Context
Full hash scrub is expensive; operators need a fast shallow existence pass and
preserve deep hash verification.

## Decision
- Scrub depth selection: `[storage] scrub_depth` SHALL accept `deep` (default) or `shallow`, reject other values `EINVAL`; `SetScrubDepth`/`ScrubConfig.Depth` select behavior. Shallow SHALL only verify blob existence/open; deep SHALL verify content hash; missing blobs SHALL be tolerated in both modes.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1440
- PR: #1531
- Spec: `openspec/changes/scrub-depth-split-v1/`
- Blog: 

