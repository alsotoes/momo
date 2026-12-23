---
title: "Pins You Can Reach: S3 ?pin and a Prefix Auto-Pin Policy"
date: "2026-12-23T17:20:00Z"
draft: false
post_type: architecture
tags:
  - s3
  - pinning
  - gc
categories:
  - storage
summary: "Expose storage-internal GC pins through a PUT/GET/DELETE object ?pin subresource, add an opt-in prefix auto-pin policy with expiry, and report active pins via momo_pins_active and /health/detailed."
artifacts: [{type: spec, path: openspec/changes/pin-surface-v1}, {type: issue, id: "1577"}]
related: ["114-snapshot-routes-where-the-client-is", "033-s3-501-discipline-bucket-config", "007-at-rest-integrity-and-gc"]
difficulty: "intermediate"
pattern: "storage-safety-capability-behind-http"
teaches:
  - "Why a pin is a hash property and not an object property"
  - "How an auto-pin policy can never fail a write"
  - "Why pins sit below Object Lock and never weaken it"
---

GC pinning shipped as a storage-internal API in #1464: `Pin(hash, identity,
reason, expiresAt)`, GC and orphan deletion skip pinned blobs, expiry releases
them with an audit line. It had no caller. `LESSONS_LEARNED` item 18 stayed
"partial" for the same reason snapshots did — the capability existed, the
surface did not.

## A Pin Is About a Hash

Pins protect blobs, and blobs are content-addressed. So the S3 route does not
pin a key; it pins the hash the key currently resolves to. `GET /{bucket}/{key}
?pin` resolves the object through `GetMeta`, then asks `PinInfo(hash)`. A key
that does not exist is `404 NoSuchKey`; a key whose hash is not pinned is `404
NoSuchPin`. `PUT ?pin` takes the object's current hash and records the pin;
`DELETE ?pin` unpins it and answers 204. Content-addressability makes that
cheap and honest: two keys pointing at the same hash are protected by the same
pin, and the response reports the hash so the client can see exactly what got
protected.

The gateway's handshake is the authorization layer, and the authenticated
tenant (when multi-tenancy resolved one) becomes the pin identity. Two optional
headers carry the human part: `X-Momo-Pin-Reason` ("legal hold") and
`X-Momo-Pin-Expiry` (RFC3339, must be in the future). A malformed or past
expiry is `400 InvalidArgument`; the storage layer maps its own `EINVAL` to the
same. Pins are audited via the gateway's audit log and the storage pin audit.

## The Policy Never Fails a Write

The policy side is `[pins]`: `auto_pin_prefixes` (a comma list; `*` matches
everything) and `auto_pin_expiry_days` (0 means no expiry, up to 36500 days).
After a successful and applied write, `CASStore.Put` / `PutWithMetadata` /
`PutWithTimestamp` check the name against the prefixes and pin the hash with
identity `policy:auto-pin`. If the pin call fails, the write still succeeds —
the error is audited and logged, because a protection policy must not turn a
durable write into a failure. Prefixes are how momo's storage namespace scopes
tenants (`tenantID/` prefixes in export/erase) and the S3 gateway's single
bucket is the whole namespace, so one configuration shape covers both.

Invalid policy values fail at config load with `EINVAL` naming the key; the
daemon applies the parsed policy next to the read quorum and RecoveryQoS setup.

## Telemetry and the Boundary

`momo_pins_active` reports active (unexpired) pins, and `/health/detailed`
carries a `pins` block when the provider implements `PinStats`. Both are
zero/omitted when the store is not pin-capable — same pattern as access heat
and metadata hints.

One boundary is stated rather than blurred: pins are not Object Lock. A pin
prevents garbage collection of a blob; it does not create a WORM version, block
a delete, or hold a legal-hold flag on a version. Object Lock stays the
authority for locked versions, and a pin never bypasses it. When an operator
wants compliance-grade hold, the S3 Object Lock subresources are the tool; pins
are the storage-lifetime guard for everything else.

The lesson repeats from snapshots: a capability with no surface is a promise
nobody can keep, and the smallest honest surface is the one that names the
real identity of the thing being protected.

## References / Dig deeper

- Specification: `openspec/changes/pin-surface-v1/`
- Sibling posts: [Snapshots Where the Client Already Is](/blog/posts/114-snapshot-routes-where-the-client-is/), [S3 501 Discipline](/blog/posts/033-s3-501-discipline-bucket-config/), [At-Rest Integrity and GC](/blog/posts/007-at-rest-integrity-and-gc/)
- Docs: `docs/ARCHITECTURE.md` (GC Pinning Reconciled With Object Lock), `docs/GUIDES/CONFIGURATION.md` (`[pins]`), `docs/REFERENCE/COMPATIBILITY.md`
- Code: `src/storage/pins.go`, `src/transport/s3_pins.go`, `src/common/config.go`, `src/server/metrics_exporter.go`
- Tracking issues: https://github.com/alsotoes/momo/issues/1577, https://github.com/alsotoes/momo/issues/1464
