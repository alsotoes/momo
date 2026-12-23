# No blog post: LocalBlobStore path sanitizer barrier

`codeql-path-sanitizer-v1` (#1676) moves blob path validation into a
filepath.IsLocal barrier recognized by CodeQL; no behavior change for valid hashes.
