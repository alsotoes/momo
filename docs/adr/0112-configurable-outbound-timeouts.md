# 0112-configurable-outbound-timeouts

## Status
Accepted

## Confidence
High

## Context
Inbound deadlines were configurable, but outbound connections used a hardcoded
10 s dial timeout and 30 s idle timeout. A WAN cluster could not tolerate slower
dials; a LAN cluster could not fail over faster. The asymmetry was invisible
until an operator needed it.

## Decision
- Configurable Timeouts: Outbound dial and idle timeouts are read from `[server]` configuration.
- Defaults Preserve Behavior: Absent keys keep 10 s dial and 30 s idle.
- Invalid Values Are Refused: Zero or negative values fail at load.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/082-timeouts-are-not-universal.md

## References
- Issue: #1411
- PR: #1412
- Spec: `openspec/changes/configurable-outbound-timeouts/`
- Blog: docs/blog/posts/082-timeouts-are-not-universal.md

