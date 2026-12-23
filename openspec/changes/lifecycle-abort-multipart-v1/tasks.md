# Tasks: Lifecycle AbortIncompleteMultipartUpload

## Code

- [x] LifecycleRule.AbortIncompleteDays + AbortIncompleteDaysFor helper
- [x] XML parse/format/validation for the abort action
- [x] Reaper resolver hook with stricter-deadline-wins rule
- [x] Daemon resolver wiring from CASStore lifecycle configs
- [x] PR/merge/master checks

## Tests

- [x] src/transport/s3_lifecycle_abort_test.go parse/round-trip/invalid + reaper cases
- [x] src/server/background_maintenance_test.go resolver lookup

## Docs

- [x] ARCHITECTURE.md, REFERENCE/COMPATIBILITY.md updated
- [x] OpenSpec/ADR/blog + issue research notes + validators
