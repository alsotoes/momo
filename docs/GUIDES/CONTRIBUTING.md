# Contributing to Momo

Momo is developed with a focus on high-performance, security, and architectural cleanliness. As a project with heavy AI-agent involvement, we follow a strict development and review lifecycle.

## Development Workflow

1.  **Spec First**: All significant changes must start with an **OpenSpec** proposal in `openspec/changes/`.
2.  **Issue Linkage**: Every spec must be linked to a mirrored GitHub Issue to maintain traceability.
3.  **Feature Branching**: Work is performed in dedicated branches named `feature/<issue-number>-<description>`.
4.  **⚡ Bolt & 🛡️ Sentinel**: Code must adhere to the performance (Bolt) and security (Sentinel) patterns defined in `openspec/config.yaml` (the single source of truth for all steering rules, per Rule 39). Cumulative learnings are recorded in `.jules/bolt.md` and `.jules/sentinel.md`.

## Automated Code Review & Merge

Since this project leverages AI collaboration, Pull Requests from trusted branches are automatically reviewed by the **Gemini AI Reviewer**.

### The AI Reviewer ensures:
- **Zero-Crash Pattern**: No missing `recover()` blocks in goroutines and no unbounded readers.
- **POSIX Error Mapping**: Application errors must be matched with standard `syscall` constants.
- **Performance Integrity**: No regression in hot-path allocations.
- **Security Audit**: Detection of path traversal or injection risks.

### Autonomous Merge (All-Green Rule)
Momo utilizes an autonomous merge protocol. A PR is considered "Merge Ready" only when:
1.  The Gemini AI Reviewer provides a `✅` approval.
2.  ALL CI pipeline validations (Build, Test, Race, Goleak, etc.) are green.

Once these conditions are met, the AI Reviewer is authorized to perform an **automated merge** into the `master` branch.

### Fork Pull Requests

External contributors submit Pull Requests from forks. GitHub does **not** expose repository secrets (such as `GEMINI_API_KEY`) to workflows triggered by fork PRs. The project therefore handles fork PRs differently:

- The Gemini AI Reviewer step **skips with a notice** when the secret is unavailable; it does not fail the PR and does not review the change.
- A maintainer reviews the PR manually, approves the pending workflow runs, and performs the merge. Automated merge is not used.
- Maintainers may sync the PR branch with `master` by merging `master` into it (no rebase, no force-push). Contributor branches are never force-pushed; the contributor's commits and authorship are preserved.
- Do not work around missing secrets with `pull_request_target` plus a checkout or execution of fork code; that exposes secrets to untrusted code.
- Fork PRs still run the normal code, test, lint, and E2E checks after maintainer approval. Required checks for fork PRs are fork-safe code checks, not secret-backed jobs.

As a contributor, you do not need to fix a skipped or failed secret-backed check. Push your change to the PR branch and wait for maintainer review; if you need to sync with `master`, merge it normally and do not force-push.

### AI-to-AI Loop & Circuit Breaker
Automated maintenance agents (e.g., **@google-labs-jules**) can automatically fix issues identified by the Reviewer. To prevent infinite loops, a **3-push circuit breaker** is enforced. If an agent fails to resolve all issues within 3 attempts, the loop is locked, and manual intervention by **@alsotoes** is required.

### Autonomous Traceability
To satisfy **Steering Rule #11**, the Gemini AI Reviewer is authorized to autonomously create and link tracking issues to any Pull Request that lacks them. These issues are prefixed with `[Auto-Trace]` and use the `Resolves` keyword for formal linkage.

## CI/CD Pipeline

Every Pull Request must pass the full suite of validations before merging. See **[docs/TESTING.md](TESTING.md)** for a complete breakdown of every workflow, test suite, and step.

Summary:
- **Unit Tests**: All tests in `src/` (including `src/p2p/`) must pass with `-race` enabled.
- **Benchmark Gate**: Performance must not degrade by more than 5% (via `benchstat` comparison).
- **E2E Tests**: File replication across 3 nodes (all protocols) + P2P gossip convergence and failure detection.
- **Smoke Tests**: Physical file replication verified across 4 suites (**TCP, QUIC, S3-TCP, S3-QUIC**).
- **Scale & CAS**: Content-addressable storage scale testing with CRUSH placement.
- **Contract Tests**: Wire protocol contract verification (handshake, metadata, round-trip, RPC framing).
- **Metrics E2E**: Prometheus `/metrics` endpoint format and counter increment verification.
- **Scanner-Safe Secrets (Rule 29)**: All dummy tokens must be annotated with `// notsecret` or `# notsecret`. Enforced by `.github/scripts/check-notsecret.sh` in both the pre-commit hook and CI.
- **Version Consistency**: Go versions must be synchronized across all config files.

## Pre-Commit Hook

Install the pre-commit hook with `make install-hooks`. It runs:
1. **Rule 29 check** (`check-notsecret.sh`) — fails if any dummy token lacks the `notsecret` annotation.
2. **Benchmark sync** — regenerates `docs/PERFORMANCE.md` and `.github/data/benchmark_history.csv` with latest benchmark results.

---
*Momo is a collaborative effort between human developers and AI agents (Gemini CLI, @google-labs-jules).*
