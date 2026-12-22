---
github_issue_id: 1513
github_issue_url: https://github.com/alsotoes/momo/issues/1513
github_issue_title: "feat(recovery): wire rebalance into shared RecoveryQoS and document EC repair seam"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, design, automation, severity:medium]
github_pr_id:
---
# Change: Recovery QoS Follow-Up (Shutdown Cancel + Rebalance Integration)

**PR:** https://github.com/alsotoes/momo/pull/1515

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1512 (shutdown cancellation fix, merged)
- https://github.com/alsotoes/momo/issues/1513 (rebalance/EC follow-up)
- https://github.com/alsotoes/momo/issues/1427 (EC repair consumer seam)

## Why

#1439 left two follow-ups: paused/throttled QoS waits could block shutdown, and
rebalance still bypassed the shared RecoveryQoS budget. EC repair (#1427) remains
a class seam only until implemented.

## What Changes

- Store shutdown channel cancels scrub/rebuild QoS waits and concurrency
  acquires (`WaitDone`/`AcquireDone`), avoiding shutdown hangs while paused.
- `[recovery_qos]` gains `rebalance_ops_per_sec` and `rebalance_bytes_per_sec`
  (>=0, 0 unlimited); rebalance shed/placement/domain passes wait and acquire
  through the shared scheduler (`RecoveryRebalance`), while the existing
  `[rebalance] max_bandwidth_mbps` push limiter remains unchanged.
- EC repair uses the documented `RecoveryEC` class seam when #1427 lands.
- Also fixes disabled disk threshold (`disk_pause_percent=0`) preventing resume:
  resume now requires `disk_pause_percent == 0 || disk < threshold`.
- Tests: shutdown cancellation (scrub/rebuild), wait/acquire done paths,
  rebalance pass paused/unpaused, disabled disk resume, config validation.
