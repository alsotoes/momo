# Tasks — Bolt: Pre-Canonicalized Checksum Header Lookups

  `src/transport/s3_communicator.go`.
  SHA1, SHA256).
  algorithm and infers the marker.
  algorithm is discovered, every algorithm is captured and marked.
  `BenchmarkParseChecksumDynamicBaseline` (96 B/op, 4 allocs/op).

## Code

- [x] Add `checksumRequestHeaders` table (algorithm + canonical literal) in
- [x] Use the table in `parseChecksum` (probe order preserved: CRC32C, CRC32,
- [x] Use the table in `collectS3Headers` so persistence still captures every

## Tests

- [x] Tests: table matches canonical form of the response header name, every
- [x] Benchmarks: `BenchmarkParseChecksum` (0 B/op, 0 allocs/op) and
