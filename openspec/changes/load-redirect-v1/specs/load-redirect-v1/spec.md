# Load-Aware Read Redirection and Swarm Cohesion

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1451

Add opt-in, bounded load-aware read redirection with one-hop loop prevention,
hysteresis/cooldown, failure fallback, swarm cohesion, and telemetry while
preserving defaults and durability.

## ADDED Requirements

### Requirement: Opt-in load redirect configuration

The optional `[load_redirect]` section SHALL default to disabled with
`local_disk_saturated=95`, `local_inflight_saturated=1000`,
`cooldown_seconds=5`, `cohesion_ratio=2.0`, and `cohesion_min_peers=2`. Invalid
values SHALL fail configuration load with `EINVAL` naming the offending key.

#### Scenario: Defaults preserve behavior

**Given** no `[load_redirect]` section
**When** configuration loads
**Then** `LoadRedirect.Enabled` is false and the defaults are set

#### Scenario: Invalid value refused

**Given** `local_disk_saturated=101`
**When** configuration loads
**Then** loading fails with `syscall.EINVAL` naming `local_disk_saturated`

### Requirement: Saturated local node redirects to a healthy placement peer

When enabled, the policy SHALL redirect only when the local node is saturated
(disk or in-flight threshold) and an alive placement peer has a fresh healthy
load report that is less loaded than local. Unknown, dead, stale, saturated, or
out-of-placement peers SHALL NOT be chosen. Healthy local nodes SHALL NOT
redirect, bounding chains to one hop.

#### Scenario: Saturated local picks healthy alive peer

**Given** local load saturated and placement peers 1 (healthy) and 2
(saturated)
**When** `RedirectTarget` runs
**Then** peer 1 is chosen and an attempt is counted

#### Scenario: Healthy local serves locally

**Given** local load below thresholds
**When** `RedirectTarget` runs under disabled cohesion
**Then** no redirect occurs

#### Scenario: Dead or stale peers rejected

**Given** the only placement peer is dead or has a stale report
**When** `RedirectTarget` runs
**Then** the decision is rejected and counted

### Requirement: Cooldown and cohesion bounds

A per-peer cooldown SHALL block repeated redirects to the same peer for
`cooldown_seconds`, bounded by daemon count. With cohesion enabled
(`cohesion_ratio > 0`) and at least `cohesion_min_peers` fresh peer reports,
local in-flight >= `cohesion_ratio` × peer median SHALL trigger redirect to a
healthier placement peer and count a cohesion decision.

#### Scenario: Cooldown blocks immediate repeat

**Given** a peer was just selected as redirect target
**When** another redirect is attempted within the cooldown
**Then** that peer is skipped and a rejection is counted

#### Scenario: Cohesion aligns with peer median

**Given** local in-flight is twice the fresh peer median and not saturated
**When** `RedirectTarget` runs
**Then** a healthier peer is selected and cohesion is counted

### Requirement: Storage redirection with verification and fallback

`CASStore.openVerifiedBlob` SHALL invoke the optional redirect seam before the
local path, stream verified bytes from the chosen peer, and fall back to the
local/degraded path when fetch fails. Redirect failures SHALL NOT turn a
readable blob into an error. Failure and success outcomes SHALL be reported.

#### Scenario: Redirect success serves peer bytes

**Given** a redirect source choosing a peer that serves matching bytes
**When** the blob is opened
**Then** the peer bytes are returned and success is reported

#### Scenario: Failed target falls back locally

**Given** a local valid blob and a redirect target whose Fetch fails
**When** the blob is opened
**Then** local bytes are returned and failure is reported

#### Scenario: No redirect target keeps local behavior

**Given** policy declines to redirect
**When** the blob is opened
**Then** local bytes are returned and no redirect is reported

### Requirement: Telemetry and durable-neutrality

The daemon SHALL emit `momo_load_redirect_attempts_total`,
`momo_load_redirect_successes_total`, `momo_load_redirect_fallbacks_total`,
`momo_load_redirect_rejections_total`, and
`momo_load_redirect_cohesion_total`, and an optional `/health/detailed`
`load_redirect` block (omitted without provider). Redirection SHALL be read-only
and SHALL NOT alter placement, durability, or writes.

#### Scenario: Health and metrics include counts

**Given** a load redirect status provider with counters
**When** health is read and metrics scraped
**Then** the block and all five series reflect the counters

#### Scenario: Missing provider zero and omit

**Given** no status provider
**When** health is read and metrics scraped
**Then** health omits `load_redirect` and the series render zero
