# Tasks

## Code

- [x] 1.1 `transport.MultipartStats()` snapshot (uploads + summed part sizes)
- [x] 1.2 Emit `momo_multipart_uploads_active` and `momo_multipart_spill_bytes`
- [x] 1.3 Emit both families at zero when idle
- [x] 1.5 Live daemon: 0/0 idle, 1/2097152 with one 2 MiB part
- [x] 1.6 Grafana panel + docs

## Tests

- [x] 1.4 Tests: sum across uploads and parts, empty map, exporter output
