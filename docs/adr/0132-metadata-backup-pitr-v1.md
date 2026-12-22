# 0132-metadata-backup-pitr-v1

## Status
Proposed

## Confidence
Low

## Context
`momo backup` and `restore` are manual BoltDB snapshot/file-copy operations. R6 v2 deferred automated snapshots, retention, and write-ahead/PITR recovery, leaving metadata recovery dependent on operator discipline. Nodes need bounded, scheduled, verifiable metadata snapshots and a tested restore path.

## Decision
- Configurable Snapshot Schedule: The daemon SHALL support explicit metadata snapshot interval and retention settings; absent settings MUST preserve current behavior (no automatic snapshots).
- Retention and Disk Bounds: Snapshot pruning SHALL keep the configured retention set and SHALL refuse unsafe configurations before starting.
- Restore Verification: A restore verification operation SHALL validate the restored database and metadata consistency before it is accepted.
- Observable Health: Snapshot attempts, failures, last success time, and retained count SHALL be observable without exposing filesystem paths in unauthenticated responses.
- Snapshot Safety: Snapshots SHALL NOT block foreground metadata writes unboundedly and SHALL recover from crash/restart without exposing a partial file as a snapshot.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1457
- PR: #1529
- Spec: `openspec/changes/metadata-backup-pitr-v1/`
- Blog: 

