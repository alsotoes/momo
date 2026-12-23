---
github_issue_id: 1577
github_issue_url: https://github.com/alsotoes/momo/issues/1577
github_issue_title: "feat(storage): expose GC pinning via public API and add per-bucket/tenant pin policies (LESSONS #6/#18)"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:medium, security, design]
github_pr_id: 1682
---
# Change: Public Pin Surface, Auto-Pin Policy and Pin Telemetry

**PR:** https://github.com/alsotoes/momo/pull/1682

**Related Issues:** https://github.com/alsotoes/momo/issues/1577, https://github.com/alsotoes/momo/issues/1464

## Why

GC pins (#1464) were storage-internal: no HTTP surface, no policy, no
telemetry, so `LESSONS_LEARNED` item 18 stayed partial.

## What Changes

- S3 object subresource `?pin` (#1577): `PUT /{bucket}/{key}?pin` (optional
  `X-Momo-Pin-Reason`, RFC3339 `X-Momo-Pin-Expiry`) pins the object's current
  hash, `GET ...?pin` reports the active pin (`<PinInfoResult>`), `DELETE
  ...?pin` releases it (204). Missing object → 404 `NoSuchKey`; unpinned on GET
  → 404 `NoSuchPin`; invalid expiry → 400; store without capability → 501.
  Authorization is the gateway handshake; audit lines record pin/unpin; pins
  never bypass Object Lock.
- `[pins]` config: `auto_pin_prefixes` (comma list, `*` = all) and
  `auto_pin_expiry_days` (0 = no expiry, 0..36500, EINVAL otherwise).
  `CASStore.SetPinPolicy` applies policy pins (`policy:auto-pin` identity) after
  successful `Put`/`PutWithMetadata`/`PutWithTimestamp`; pin failure never fails
  the write. Wired in daemon_runtime next to read quorum/QoS.
- Telemetry: `CASStore.PinStats`, `momo_pins_active` gauge, `/health/detailed`
  `pins` block.
- Capability seam: `PinStore` (consumer-side) asserted in `SetStore`.

## Non-Goals

- No identity-scoped multi-pin model (storage keeps one PinRecord per hash);
  no per-tenant UI; syscall.EIO handling for corrupt pin rows stays fail-closed
  in GC as before.
