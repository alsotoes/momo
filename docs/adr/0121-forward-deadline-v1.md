# 0121-forward-deadline-v1

## Status
Accepted

## Confidence
High

## Context
Forwarding replicas still waits a fixed 30 s. With 5 TiB objects allowed, a
1 GiB replica over a 20 MB/s link already takes ~51 s, so the upload is failed
even though local storage succeeded; larger objects can never finish.

## Decision
- Size-Aware Deadline: The server SHALL compute the forwarding wait as `base + size / min_rate`, capped at `max_timeout`.
- Defaults Preserve Small-Object Behavior: Absent keys SHALL keep the historical 30 s wait for objects at or below ~300 MiB.
- Scaling Can Be Disabled: `replication_forward_min_rate=0` SHALL restore a fixed base deadline.
- Invalid Values Are Refused: The loader SHALL reject a non-positive base, a negative rate, or a cap below the base.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/085-a-deadline-that-scales-with-the-object.md

## References
- Issue: #1419
- PR: #1420
- Spec: `openspec/changes/forward-deadline-v1/`
- Blog: docs/blog/posts/085-a-deadline-that-scales-with-the-object.md

