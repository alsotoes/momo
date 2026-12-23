# Tasks: lease_timeout Wiring

## Code

- [x] Config accepts lease_timeout with 1..3600 bounds, EINVAL otherwise
- [x] S3Communicator deleteLeaseTimeout + SetDeleteLeaseTimeout + acquireDeleteLease consumption
- [x] configureCluster wiring from cfg.P2P.LeaseTimeout
- [x] PR/merge/master checks

## Tests

- [x] src/common/config_lease_timeout_test.go defaults/bounds/EINVAL
- [x] src/transport/s3_delete_lease_timeout_test.go configured duration capture
- [x] Config honesty test keeps only metadata_ttl refused

## Docs

- [x] CONFIGURATION.md, conf/momo.conf, REFERENCE/P2P.md updated
- [x] OpenSpec/ADR/blog + issue research notes + validators
