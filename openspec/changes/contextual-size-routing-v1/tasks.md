# Tasks: Contextual Size-Bucket Routing Gate

## Code

- [x] Reject `size_buckets` at config load when `replication_order` has no Chain/Splay
- [x] Emit one bounded audit warning per daemon when PrimarySplay ignores buckets
- [x] Keep mixed orders and default-disabled behavior unchanged

## Tests

- [x] Config: PrimarySplay-only and None-only orders with buckets fail EINVAL
- [x] Config: mixed order with buckets succeeds; empty buckets/disabled unchanged
- [x] Runtime: PrimarySplay mode unchanged + single audit warning; Chain/Splay still route
- [x] `go test -race ./src/common ./src/server ./src/metrics ./src/replication_order`
- [x] `go build ./...`, `go vet ./...`, `gofmt`

## Spec / Docs / Compliance

- [x] OpenSpec change linked bidirectionally with issue #1482
- [x] Docs updated: CONFIGURATION, REPLICATION_ORDER, REPLICATION_STRATEGIES, POLYMORPHIC_SYSTEM, ADAPTIVE_GAPS, ARCHITECTURE, conf/momo.conf
- [x] ADR generated via `make adr-sync` + blog post per Rule 76 (bidirectional related links)
- [x] `openspec validate --strict`, `make adr-sync-check`, `make blog-check`, `make lint`
- [x] PR with `Resolves #1482` from green master; wait master gate + Sonar
