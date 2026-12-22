---
github_issue_id: 1419
github_issue_url: https://github.com/alsotoes/momo/issues/1419
github_issue_title: "feat(server): size-aware replication forwarding deadline"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation]
github_pr_id:
---
# Change: Size-Aware Replication Forwarding Deadline

**PR:** https://github.com/alsotoes/momo/pull/1420

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1419 (business brief)
- https://github.com/alsotoes/momo/issues/1403 (umbrella: adaptive systems maturity)

## Why

Forwarding replicas still waits a fixed 30 s. With 5 TiB objects allowed, a
1 GiB replica over a 20 MB/s link already takes ~51 s, so the upload is failed
even though local storage succeeded; larger objects can never finish.

## What Changes

- `[server] replication_forward_timeout` (base, default 30 s)
- `[server] replication_forward_min_rate` (MiB/s, default 10; 0 disables scaling)
- `[server] replication_forward_max_timeout` (cap, default 600 s)
- Deadline = base + size / rate, capped at max. The configured dial/idle
  timeouts still detect stalled peers; the total bound only prevents a hung
  forwarder from blocking a handler forever.

## Non-Goals

- Making replication asynchronous or changing write-quorum semantics.
- Changing the upload's absolute data-transfer deadline.
