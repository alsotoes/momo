# No blog post: metadata shard split protocol

`metadata-shard-split-v1` (#1452) adds an internal versioned ring split
protocol and migration union routing; no user-facing API or deployment change
beyond opt-in `[momofs] metadata_shard_split_*` knobs. Docs and P2P reference
cover operator semantics; no blog post.
