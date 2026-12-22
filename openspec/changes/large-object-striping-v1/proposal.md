---
github_issue_id: 1463
github_issue_url: https://github.com/alsotoes/momo/issues/1463
github_issue_title: "feat(storage): add progressive file layout and large-object striping"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:medium, design]
github_pr_id:
---
# Change: Opt-In Large-Object Striping

**PR:** https://github.com/alsotoes/momo/pull/1530

**Related Issues:** https://github.com/alsotoes/momo/issues/1463

## Why

Large objects benefit from progressive striped layout while default behavior
must stay unchanged.

## What Changes

- `[storage] large_object_stripe_size` (bytes, default 0 disabled; valid 0 or
  >=4096, EINVAL otherwise); `CASStore.SetStripeSize`.
- Large puts above threshold split into stripe blobs `hash.stripe.N` and record
  count/stripe size in `object_stripes` bucket in metadata tx; Get reassembles
  bounded stripe readers with closer cleanup; small/default objects unchanged.
- Tests round-trip small/large/restart/validation; docs/OpenSpec/ADR no-blog;
  full HPC striping/migration integration remains follow-up.

## Non-Goals

- No CAS hash/format change, default-on striping, EC parity (#1427), new
  dependency.
