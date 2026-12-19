# CRUSH-lite → Full CRUSH: Convergence Analysis

**Status:** Research / proposal for [#1408](https://github.com/alsotoes/momo/issues/1408)
**Scope:** Evaluate whether Momo should add a hierarchical, Ceph-style CRUSH mode and, if so, how it can converge from today's `CRUSH-lite` without breaking Momo's core directives.
**Related:** [`CRUSH.md`](CRUSH.md) (current algorithm), [`DESIGN_PRINCIPLES.md`](../CORE/DESIGN_PRINCIPLES.md), [`DESIGN_DECISIONS.md`](../CORE/DESIGN_DECISIONS.md) (DD-2), [`ADAPTIVE_SYSTEMS.md`](../CORE/ADAPTIVE_SYSTEMS.md), R1 `openspec/changes/r1-failure-domains/`, R11 `openspec/changes/r11-stigmergic-rebalance/`.

---

## 1. Verdict

**Adopt the idea as a staged convergence, not as a wholesale port of RADOS CRUSH.**

| Proposal | Verdict | Why |
| --- | --- | --- |
| Keep `CRUSH-lite` — Momo's shipped high-performance flat WRH — as the default | **Yes** | It already satisfies every core directive for small and medium clusters, with ~300 ns/op and zero allocations in the measured placement path. |
| Add a third, "hierarchical lite" mode between flat and full CRUSH | **No, not now** | It would be a new placement mode to maintain, test and version for a capability that only deep-tree deployments need — exactly the deployments the issue says should use full CRUSH. Keep two modes: lite or full CRUSH. |
| Add an explicit placement map identity/epoch and mismatch detection | **Yes, mandatory before any placement change** | Without it, two nodes with different configs silently disagree about where data lives. This risk exists today and grows with any hierarchy. |
| Add a full CRUSH tree/rule engine as an **optional** mode | **Later, only on measured need** | Useful beyond a scale/feature threshold, but it imports map epochs, rules, buckets, tunables, version compatibility, and a balancing story that Momo does not have. |
| Replace `CRUSH-lite` with Ceph-style CRUSH semantics (PGs, acting/up sets, monitors, upmap) | **No** | Momo's replication is blob-oriented (chain/splay/primary-splay), not placement-group-oriented. Importing PG semantics would be an architectural rewrite, not a placement upgrade. |
| Make placement pluggable | **Yes** | Already an explicit adaptive-systems goal ("placement algorithm → can add new algorithms"); a `PlacementStrategy` seam keeps the lite path untouched and lets full CRUSH live behind config. |

**One-sentence recommendation:** keep the shipped flat `CRUSH-lite` as the default, add a placement-fingerprint guard now, and add full CRUSH as an opt-in replicated subset for deployments that demonstrably need a deep tree — with no intermediate third mode and no PG model.

---

## 2. What the issue asks

> "CRUSH has many nodes in the tree, so a full domain failure is rare; not all deployments need it, and using CRUSH lite can speed up these deployments. In this case, only deployments that need the full tree should use the full CRUSH from RADOS."

The idea is sound in framing: full CRUSH is a capability, not a default. In this document **CRUSH-lite means Momo's shipped flat implementation** — Weighted Rendezvous Hashing with a single optional failure-domain label, optimized for minimal allocations (see `CRUSH.md`). It is not a hierarchical variant. The open questions are therefore where the crossover point is and whether a full-CRUSH mode can preserve the core guarantees.

---

## 3. Where Momo is today

### 3.1 Algorithm

`src/common/crush.go` implements **Weighted Rendezvous Hashing (WRH)** with a flat failure-domain constraint, documented as `CRUSH-lite` in [`CRUSH.md`](CRUSH.md). This is the "CRUSH-lite" the issue refers to — Momo's high-performance, flat placement implementation:

- Score per node: `-weight / ln(uniform_hash(objectHash, nodeID))`.
- Sort descending, take top `R`, or greedily take one node per distinct `failure_domain`.
- Weights come from `[daemon.N] weight` and `drain` (`common.NewClusterMap`, #1409).
- Domains are a **single optional label** per node; no hierarchy, no buckets, no rules.
- The hot path hashes every eligible node: `O(N)` SHA-256 + `O(N log N)` sort per placement call, measured at roughly 300 ns and 0 allocations for small clusters.

### 3.2 Map distribution

`NewClusterMap` is built **at boot** from `cfg.Daemons` (`daemon_runtime.go:268`, `rebuild_source.go:127`, `version_replication.go:52`). There is no map epoch, fingerprint, or divergence check. Two nodes started with different `momo.conf` files already compute different placements today; nothing detects it.

### 3.3 What placement does and does not guarantee

- Deterministic for a fixed node list, weights, domains, and algorithm version.
- Minimal movement on node add/remove is a property of WRH, but enabling a new topology or algorithm changes placement for affected hashes and triggers migration.
- Placement is **intent**, not truth: R11 probes peers live (`HasBlob`) and migrates duplicates; R2 rebuilds missing copies. There is no persisted per-object location record (DD, R11).
- Metadata replication uses a separate consistent-hash ring with its own replication factor (DD-2). Do not unify the two rings.

### 3.4 Prior decision boundary

R1 deliberately scoped out hierarchical CRUSH:

> "Hierarchical CRUSH buckets / Ceph-style full CRUSH (design decision is flat + failure-domain constraint, consistent with `CRUSH-lite`)."

#1408 therefore asks to revisit an explicit, documented boundary. That is allowed, but it must be reopened as a decision, not slipped in as an optimization.

---

## 4. What full CRUSH adds — and what it costs

### 4.1 Capabilities

From Ceph's model ([CRUSH maps](https://docs.ceph.com/en/latest/rados/operations/crush-map/), [map editing](https://docs.ceph.com/en/latest/rados/operations/crush-map-edits/), [Weil et al., 2006](https://ceph.io/assets/pdfs/weil-crush-sc06.pdf)):

| Capability | CRUSH-lite | Full CRUSH |
| --- | --- | --- |
| Multi-level topology (region → zone → rack → host) | Flat single label | Arbitrary bucket tree |
| Placement policy per pool/bucket | One global rule | Rule sets (`take`, `choose`, `chooseleaf`, `firstn`/`indep`, MSR) |
| Heterogeneous device selection | Weight only | Weights + device classes (`hdd`, `ssd`, `nvme`) |
| Movement optimization | WRH minimal movement on membership change | `straw2` moves data only to/from the changed item; bucket-type changes can move data |
| Candidate-set cost | Hash all nodes, sort all | Tree descent; bucket algorithm trade-offs (`uniform` O(1), `list` O(n), `tree` O(log n), `straw2` O(n) per bucket) |
| Map lifecycle | Static boot config | Versioned map with epochs, incremental updates, compatibility floors |

### 4.2 Costs Ceph pays that Momo would inherit

1. **Map epochs and currentness.** CRUSH is deterministic only *relative to its inputs*; a stale map deterministically produces stale placement. Ceph tags operations with the map epoch and queues work until the local map is new enough ([map message handling](https://docs.ceph.com/en/latest/dev/osd_internals/map_message_handling)). Momo has no epoch today.
2. **Compatibility floors.** Bucket types, tunables, upmap and MSR rules each impose a minimum client version; Ceph tracks this explicitly ([require-min-compat-client](https://docs.ceph.com/en/latest/rados/operations/require-min-compat-client)). A Momo equivalent must refuse or degrade mixed-version placement rather than silently diverge.
3. **A balancer is not part of CRUSH.** With uneven domains, CRUSH alone strands capacity: the largest failure domain can usefully hold at most `1/n` of a pool, and straw2 draws a used domain again rather than overfilling it ([failure-domain calculator](https://docs.ceph.com/en/latest/rados/operations/fdcalc), [Slicing the Pie, 2026](https://ceph.io/en/news/blog/2026/slicing-the-pie)). Ceph closes the gap with the `upmap` balancer, which requires client support ([balancer](https://docs.ceph.com/en/latest/rados/operations/balancer), [upmap](https://docs.ceph.com/en/latest/rados/operations/upmap)). Momo's R11 is pressure shedding, not a global placement optimizer.
4. **Rules and tunables are a language.** They are powerful and easy to misconfigure; a bad rule can make a pool unplaceable or move a large fraction of data. Ceph ships `crushtool --test/--compare` for validation. Momo would need equivalent tooling and tests.
5. **CRUSH is placement only.** Recovery, peering, scrubbing and rebalancing are separate machinery in RADOS. In Momo, R2/R11 do that work at the blob layer; full CRUSH would not replace them.

---

## 5. Evaluation against Momo's directives

Legend: **+** strengthens, **−** weakens or risks, **0** neutral.

| Directive | Effect | Assessment |
| --- | --- | --- |
| 1. Read From Any Node | **+ / −** | Deterministic computation from a shared map strengthens it. Divergent maps turn "any node" into "some nodes disagree", so an epoch/visibility guard is required. Stored replica sets and live probing limit the damage but do not remove it. |
| 2. Zero Single Point of Failure | **+ / −** | CRUSH itself has no coordinator, matching the tenet. Map *distribution* can accidentally introduce one (a map service, a privileged "map owner"). Config-derived maps or gossip-advertised epochs with deterministic derivation avoid a new coordinator. |
| 3. Customer-Transparent Complexity | **+** | Topology- and policy-driven placement remains invisible to clients. |
| 4. Multi-Scheme Replication | **0** | Orthogonal: chain/splay selection can consume any replica target set. Erasure coding would benefit from rules later, but is a separate effort. |
| 5. Self-Healing | **0** | Placement intent only; R2/R11 still perform repair and migration. |
| 6. Massively Scalable | **+** | The strongest argument: flat WRH hashes every node; a tree reduces candidate work and makes 1k–10k-node maps practical. Note this is only guaranteed with tree buckets/early pruning, not with a naive straw2-over-all-leaves port. |
| 7/8. Multi-Backend / Multi-Tenant | **+** | Device classes and per-pool rules map naturally to backend tiers and tenant policies. |
| 9–14. GDPR/AI/search/HPC/cloud | **0 / +** | Indirect; capability tags ("NVMe tier", "GPU-adjacent") become expressible as rules, matching the adaptive-systems Phase 8 plan. |
| Simplicity / auditability (Standards) | **−** | A rule engine, epochs, tunables and balancer are a large new surface. Only justified behind a config gate and a measured crossover. |
| Complexity gate (≤15 cognitive, 80% new-code coverage) | **−** | A full port is thousands of lines and a large test matrix; it must be decomposed or vendored carefully. |

### 5.1 DD-2 stays intact

DD-2 keeps metadata on a consistent-hash ring and data on CRUSH, with independent replication factors. Nothing in #1408 argues to unify them. Full CRUSH is a **data-plane** option only; metadata stays on its ring.

### 5.2 The adaptive-systems documents already anticipated this

- `ADAPTIVE_SYSTEMS.md` lists "Placement algorithm (CRUSH, consistent hashing) → can add new algorithms" as an explicit pluggability goal.
- It also lists "node capability tags + CRUSH rules" (Phase 8) for hot/warm/cold and GPU/edge tiers.
- It labels current placement "static" and proposes neuroplastic migration. That migration is R11-style movement, not a reason to import RADOS.

So the idea is directionally aligned with the roadmap; the disagreement is only about **when** the full tree is warranted.

---

## 6. Positive scenarios (when full CRUSH pays)

1. **Large, multi-level clusters.** Hundreds to thousands of nodes where flat WRH's per-placement hash-everything cost and single-label spread cannot express "3 replicas, at most 1 per zone, 2 per region".
2. **Per-pool placement policies.** Tenants or buckets needing different rules (SSD-only, erasure later, geo-pinned data). One global rule cannot express this.
3. **Heterogeneous hardware classes.** Device classes replace ad-hoc weight tuning for "all-flash tier" vs "archive tier".
4. **Geographic durability.** Region/zone/rack rules make correlated-failure isolation explicit rather than an emergent property of labels.
5. **Capacity planning.** Bucket weights and the `1/n` domain rule make stranded capacity visible and testable.
6. **Deterministic scale-out.** `straw2`'s movement property bounds rebalancing when items change, which matters at scale.

---

## 7. Negative scenarios (where it hurts)

1. **Small clusters gain nothing.** Three to ten nodes with one domain level are already served by `CRUSH-lite`; hierarchy adds config and failure modes with no placement benefit.
2. **Global migration on activation.** Switching algorithm or topology changes placement for many hashes. Without a union-read/hand-off window, reads can miss and writes can create split replica sets during a rolling restart.
3. **Divergence is silent today.** No map epoch/fingerprint exists. A full CRUSH rollout without one makes a stale config a correctness incident.
4. **Skew is not solved by placement.** Uneven domains and heterogeneous weights need a balancer or reweighting; CRUSH alone leaves capacity stranded, and Momo has no upmap equivalent.
5. **Rule misconfiguration.** A bad `take`/`chooseleaf` or insufficient domains yields degraded or unplaceable data. Ceph mitigates with validation tooling; Momo has none.
6. **PG-model mismatch.** RADOS recovery assumes placement groups, acting/up sets, and peering logs. Momo's blob-level replication and R2/R11 repair do not have those semantics; importing them would be a rewrite.
7. **Version skew.** Tunables and map features require client floors. Momo nodes are the "clients" of placement; mixed versions must be refused or constrained.
8. **Operational and test surface.** Golden vectors, movement bounds, domain invariants, cross-version compatibility, fuzzing, and performance at scale are all new obligations.
9. **Performance may not improve.** A naive port that still scores every leaf with straw2 is no faster than WRH; gains require tree descent/early pruning and careful allocation discipline (the existing ⚡ Bolt standard).
10. **Security/trust.** A map that selects targets is configuration with data-placement authority; malformed or malicious maps must be validated at load.

---

## 8. Convergence architecture

The goal is to add capability **without changing defaults**, keeping every core invariant. Phase B is mandatory; A, C and D are optional and independently shippable.

### Phase A — Optional: hierarchical domains on flat hashing (only if full CRUSH is too heavy)

**Status: deferred by default.** This is a third mode, not a redefinition of CRUSH-lite. Build it only if deployments need multi-level isolation but reject the full-CRUSH subset for complexity or performance reasons. Otherwise choose between the shipped lite and full CRUSH; two modes are easier to reason about, version, and test than three.

**Config:** extend `failure_domain` to a path, backward compatible:

```ini
[daemon.1]
failure_domain = us-east-1/zone-a/rack-7
```

A single label remains a one-level path, so existing placements are unchanged.

**Algorithm:** lexicographic domain spread. Sort by WRH score; select replicas maximizing distinct domains at level 1 (region), then level 2 (zone) within selected regions, then level 3 (rack), falling back to shared domains only when the constraint cannot be met, with the existing degraded warning. Define the objective precisely and test it against brute force for small clusters, as R1 did.

**Trade-off:** expresses multi-level isolation with roughly 100–200 lines and no rule engine, but it becomes a permanently supported algorithm with its own fingerprint/version and movement semantics. The full-CRUSH subset in Phase C covers the same need with one extra mode boundary; prefer it when the tree is genuinely required.

**Invariants:** identical to today for one-level domains; same hash + same topology → same placement; R replicas always returned if enough eligible nodes.

### Phase B — Placement identity and transition safety (mandatory)

Compute a `PlacementFingerprint` over the canonical topology and algorithm parameters: sorted node IDs/addresses, weights, drain, normalized domain paths, algorithm name and semantic version, tunables. Expose it via config, logs, metrics and peer handshake.

- Nodes that agree on fingerprint must agree on placement (pinned by golden tests).
- On mismatch: **refuse to serve new writes with a changed target set** (or enter an explicit read-only/union mode), log, and emit a metric. Reads keep working via stored replica sets and live `HasBlob` probing.
- Operators get a `placement-diff` tool: sample N hashes under old and new maps, report movement percentage and domain violations **before** enabling.

Distribution options:
1. **Config-derived (simplest):** operator distributes identical config; fingerprint is derived, not authoritative. Fits Momo's "single binary, no coordinator".
2. **Gossip-advertised (later):** peers exchange fingerprints; a minority mismatch is flagged; never introduce a map-owner coordinator.

**Rollout:** canary one node/rack, observe fingerprint metrics and misplaced ratio, then roll. Rollback restores the previous config; placement intent returns to the old map while data remains reachable via probe/rebuild.

### Phase C — Optional full-CRUSH subset (only on measured need)

Introduce a `PlacementStrategy` seam:

```go
type PlacementStrategy interface {
    Place(objectHash string, replicationFactor int) ([]*Node, error)
    Fingerprint() string
}
```

Implement a **minimal replicated CRUSH** behind `[placement] algorithm = crush` (default `lite`):

- Bucket types: `root`, `region`, `zone`, `rack`, `host`, leaf nodes.
- `straw2` buckets; fixed, versioned tunables (no runtime tunable editing initially).
- One rule shape: `take <root>; chooseleaf firstn R type <configured-domain>`.
- Replicated pools only; no MSR, no erasure rules, no per-pool rule language, no device classes, no upmap.
- Validation at load: every node reachable in tree, weights > 0, enough domains for `R` (warn otherwise), no duplicate IDs, canonical serialization for fingerprint.
- Golden vectors ported from `crushtool` for a canonical map; movement tests on add/remove/weight change.

**Performance requirement:** the tree mode must demonstrate a measured win over lite at the target node count (placement CPU, allocations, p99), or it does not ship. A straw2-over-all-leaves port that merely renames WRH is rejected.

**Balance requirement:** document and measure skew. Either accept a documented ceiling, add deterministic reweighting, or fund an upmap-like correction with epoch support. Do not claim Ceph balance parity without a balancer.

### Phase D — Policy breadth (not before demand)

Per-bucket/per-tenant rules, device classes, erasure-coded rules, MSR, online tunables. Each is a separate decision with its own compatibility floor. Most deployments will never need them.

### What **not** to import

Monitors/Paxos, OSD maps, PG peering, acting/up sets, `pg-upmap`, MDS. Momo's no-coordinator, blob-oriented model is the differentiator; importing these would erase it.

---

## 9. Graduation criteria

| Trigger | Action |
| --- | --- |
| Multi-level physical isolation required (region/zone/rack) even at small scale | Full CRUSH (Phase C); consider optional Phase A only if full CRUSH is rejected as too heavy |
| Any placement-affecting config change (weights, drain, domains, algorithm) | Phase B (non-negotiable) |
| >100–200 nodes **and** measured placement CPU/p99 or memory becomes material | Phase C |
| Per-pool/tenant placement policies or device classes required | Phase C/D |
| Erasure-coded pools needing rule-driven shard placement | Phase D |
| Skew from uneven domains/weights exceeds an agreed threshold with no balancer | Fund balancing **before** Phase C claims |
| Deployment fits ≤~100 nodes, one or two domain levels, homogeneous weights | Stay on lite; do not add Phase C |

Default remains `algorithm = lite`. Full CRUSH is opt-in, fingerprint-pinned, and reversible.

---

## 10. Verification strategy

1. **Golden vectors:** pinned `(topology, algorithm, tunables, hash) → nodes` for lite, the CRUSH subset, and optional hierarchical lite if it is ever built; fail on any unpinned change.
2. **Determinism and order invariance:** shuffled daemon order, map reconstruction, and node restarts yield identical placement.
3. **Domain invariants:** maximized distinct domains; degraded warning when `R` > domains; no duplicate nodes; zero-weight/drained nodes never selected.
4. **Movement bounds:** adding one node moves ≈`1/(n+1)` of hashes for WRH; `straw2` moves only to/from the changed item; measure and bound during hierarchy changes too.
5. **Cross-version compatibility:** mixed fingerprints are detected; a compatibility matrix maps algorithm/tunable versions to minimum node version; refuse unsafe mixes.
6. **Fuzz/validation:** malformed topology paths, duplicate IDs, empty/oversized maps, huge `R`, insufficient domains.
7. **Performance:** 10/100/1k/10k nodes; CPU, allocations, p99 placement latency; tree vs flat; reject regressions.
8. **Failure simulations:** whole-domain loss, stale map, node drain, rolling restart with mixed fingerprints, rollback.
9. **Migration rehearsal:** `placement-diff` on production-like hash samples before enablement; R11 misplaced metrics during rollout; stop conditions.

---

## 11. Answers and open questions for #1408

What this analysis concludes:

- `CRUSH-lite` is the shipped flat, high-performance implementation, and it is the right default; the issue's instinct is correct.
- The cheapest mandatory step is **placement identity** (fingerprint/epoch), not a new placement algorithm.
- Do not build an intermediate "hierarchical lite" by default: go from lite to the full-CRUSH subset for deployments that need a tree.
- Full CRUSH is justified only by measured scale or policy needs, and then only as a replicated subset.

Open questions for the author/maintainers:

1. What is the intended trigger for full CRUSH: node count, number of domain levels, per-pool rules, device classes, or erasure coding?
2. How should the map be distributed: operator config (no coordinator) or gossip (faster convergence, higher divergence risk)? Who owns the epoch authority?
3. Is a balancer in scope? CRUSH alone leaves capacity stranded on uneven domains; R11 is pressure shedding, not upmap.
4. Can we require every node to run the same placement fingerprint/version before serving writes? This is the simplest safety rule and should be explicit.
5. Is importing Ceph code (CGO) acceptable, or is a clean-room Go subset required? The complexity budget favors a small subset.
6. Do we ever want PG semantics (acting/up sets, peering), or only replica-target selection? This analysis recommends the latter.
7. Is a hierarchical-lite third mode worth maintaining, or should the only two choices be lite and full CRUSH? This document recommends two.

---

## 12. References

### Momo
- Current algorithm: [`docs/REFERENCE/CRUSH.md`](CRUSH.md), `src/common/crush.go`
- Principles: [`docs/CORE/DESIGN_PRINCIPLES.md`](../CORE/DESIGN_PRINCIPLES.md)
- Decisions (DD-2 two rings): [`docs/CORE/DESIGN_DECISIONS.md`](../CORE/DESIGN_DECISIONS.md)
- Adaptive goals: [`docs/CORE/ADAPTIVE_SYSTEMS.md`](../CORE/ADAPTIVE_SYSTEMS.md)
- R1 failure domains: `openspec/changes/r1-failure-domains/`
- R11 rebalance: `openspec/changes/r11-stigmergic-rebalance/`
- Capacity weights/drain: `openspec/changes/capacity-aware-placement/`
- Issue: [#1408](https://github.com/alsotoes/momo/issues/1408)

### Ceph / CRUSH
- Weil, Brandt, Miller, Maltzahn. *CRUSH: Controlled, Scalable, Decentralized Placement of Replicated Data* (SC 2006): https://ceph.io/assets/pdfs/weil-crush-sc06.pdf
- CRUSH maps (hierarchy, buckets, rules): https://docs.ceph.com/en/latest/rados/operations/crush-map/
- Editing maps (straw2, tunables, validation): https://docs.ceph.com/en/latest/rados/operations/crush-map-edits/
- Balancer: https://docs.ceph.com/en/latest/rados/operations/balancer
- pg-upmap: https://docs.ceph.com/en/latest/rados/operations/upmap
- Failure-domain capacity calculator: https://docs.ceph.com/en/latest/rados/operations/fdcalc
- Minimum compatible client (feature floors): https://docs.ceph.com/en/latest/rados/operations/require-min-compat-client
- Map epochs / message handling: https://docs.ceph.com/en/latest/dev/osd_internals/map_message_handling
- "Slicing the Pie: CRUSH Failure Domains and Your Capacity" (2026): https://ceph.io/en/news/blog/2026/slicing-the-pie

### Prior art / comparison
- zeta-object "crush-lite" plan (config-distributed, epoch'd map; no gossip/consensus): https://github.com/bhodgens/zeta-object/blob/main/docs/plan-distributed-zfs-backing.md


## Phase B placement identity (#1438)

Canonical `PlacementFingerprint` + gossip `MsgPlacement` mismatch guard and
`-imp placement-diff -config A -config2 B` tool are implemented. Same config
yields the same fingerprint on every node; mismatches surface in logs, metrics
and `/health/detailed` and block new writes while reads remain available.
