---
github_issue_id: 1459
github_issue_url: https://github.com/alsotoes/momo/issues/1459
github_issue_title: "feat(p2p): evaluate and add phi-accrual failure detection"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, design, triage]
github_pr_id:
---
# Change: Phi-Accrual Failure Detection for SWIM/Health

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1459 (business brief)
- https://github.com/alsotoes/momo/issues/1450 (automatic self-drain)
- https://github.com/alsotoes/momo/issues/1449 (runtime gossip/SWIM tunables)

## Why

SWIM currently relies on RTT EWMA and adaptive timeouts. Heterogeneous or WAN latency can cause false suspicion and feed premature failover or drain decisions. Phi-accrual failure detection provides a statistical suspicion score over heartbeat arrival distributions.

## What Changes

- Evaluate phi-accrual parameters and detection behavior against current SWIM ack/RTT data with benchmarked simulation.
- Integrate a bounded phi suspicion score into SWIM/lease/drain decision inputs with hysteresis, minimum samples, and safe defaults; preserve existing wire semantics.
- Expose metrics/health for observed phi, threshold crossings, and decisions; provide rollback/config bounds.

## Non-Goals

- Replacing SWIM gossip or changing wire formats incompatibly.
- Automatic deletion or immediate drain from a single anomaly.
- Hidden behavior changes when the feature is disabled.

## Impact

- **Principles**: Zero SPOF, Self-Healing; adaptive immune/homeostasis models.
- **Operations**: more accurate failure detection in heterogeneous clusters; bounded memory/time.
- **Config**: opt-in/bounded parameters with backward-compatible defaults.
