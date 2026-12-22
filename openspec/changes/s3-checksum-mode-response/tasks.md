# Tasks

## Code

- [x] 1.1 Gate `x-amz-checksum-*` behind `x-amz-checksum-mode: ENABLED` (GET)
- [x] 1.2 Gate it on HEAD as well
- [x] 1.3 Keep the explicit checksum-mode path (stored or computed) intact
- [x] 1.5 `aws-cli` multipart download verified (S3 client compatibility check)
- [x] 1.6 Docs describe checksum-mode semantics

## Tests

- [x] 1.4 Unit test pins the gating and the metadata passthrough
