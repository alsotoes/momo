# Tasks — Daemon Runtime Decomposition

## Phase 1 — Runtime Structure
- [x] Add `daemonRuntime` with the daemon's configuration, listener, storage, rebuild source, cluster map, metrics, secrets handles, P2P handles, OPRF service, and concurrency controller
- [x] Reduce `Daemon` to validate → construct → run
- [x] Move shutdown/resource ordering into `daemonRuntime.close` with the original defer order

## Phase 2 — Setup Helpers
- [x] Storage + tenancy setup (encryption key derivation, rebuild source, CAS tenancy bootstrap)
- [x] Background services (metrics endpoint, secrets manager/reload, maintenance, lifecycle, admission homeostasis)
- [x] P2P bootstrap and OPRF service construction
- [x] Acceptance loop (`run`) with unchanged accept/semaphore/shutdown behavior

## Phase 3 — Connection Path
- [x] `serveConnection`: metrics, panic recovery, admission, ACK/close defer ordering
- [x] Communicator capability injection
- [x] Handshake, peer/client mode resolution, external-client downgrade, mode echo, metadata deadline
- [x] Metadata receive + hash/name/path/size validation
- [x] Dedup decision and metadata status
- [x] Placement + per-mode replication (none/chain/splay) + forward tracking + write quorum + success metrics

## Phase 4 — Verification
- [x] `go build ./...`, `go test -race ./...` green
- [x] `golangci-lint` gocognit new-code clean (every changed function < 15)
- [x] `make test-e2e` and `make test-e2e-failover` green
- [x] `go work vendor` parity
- [x] Blog post per Rule 76 (teach the extraction) or `no-blog` justification
- [x] `make adr-sync` (Rule 78)
- [x] PR body with `Resolves #1395`

## Verification
- [x] code: Daemon reduced to constructor + Run; all helpers under 15 cognitive complexity
- [x] test: `go test -race ./src/server`, full `go test ./...`, `make test-e2e-failover` green
- [x] doc: proposal, spec, ADR 0095, blog 079
