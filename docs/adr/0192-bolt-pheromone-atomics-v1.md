# 0192-bolt-pheromone-atomics-v1

## Status
Accepted

## Confidence
High

## Context
Of the four remaining Bolt hot-path items in `docs/momofs/PERFORMANCE_SECURITY.md`,
B8 (pheromone routing) used an RWMutex-protected map on the client selection
path and B3 (integer-only hash ring) still allocated a `[]byte(key)` copy per
lookup; B1 and B7 needed an honest audit rather than code.

## Decision
- Lock-free pheromone selection: `antColonyRouter` SHALL read and update trails without locking for node ids in the table range, preserve the reward/penalty/evaporation/tuning semantics for all ids (including overflow ids), and select without data races.
- Zero-allocation ring lookup: Metadata ring lookups SHALL hash string keys without heap allocation and match the stdlib CRC32C result.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1635
- PR: #1684
- Spec: `openspec/changes/bolt-pheromone-atomics-v1/`
- Blog: 

