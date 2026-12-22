# 0119-homeostasis-thresholds-v1

## Status
Accepted

## Confidence
High

## Context
The admission controller hardcoded its load-shedding policy: above 80% CPU or
memory it halves the connection limit, above 90% it cuts to 25%. Dedicated
storage nodes can run hot without shedding; memory-tight or noisy shared hosts
need to shed earlier. Only the sampling interval was configurable.

## Decision
- Configurable Watermarks: The server SHALL read CPU/memory watermarks from `[server]` and use them in `UpdateMetrics`.
- Configurable Limits: The resulting admission limit SHALL be the configured percentage of the probed capacity for the moderate and critical tiers.
- Defaults Preserve Behavior: Absent keys SHALL behave exactly as before: 80/90 watermarks and 50%/25% limits.
- Invalid Values Are Refused: The loader SHALL reject unordered or out-of-range watermarks and limits, naming the key family.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/084-admission-does-not-know-your-hardware.md

## References
- Issue: #1417
- PR: #1418
- Spec: `openspec/changes/homeostasis-thresholds-v1/`
- Blog: docs/blog/posts/084-admission-does-not-know-your-hardware.md

