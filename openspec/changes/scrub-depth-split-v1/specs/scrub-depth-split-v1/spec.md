# Shallow/Deep Scrub Split

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1440

Split scrub into shallow existence and deep hash verification modes.

## ADDED Requirements

### Requirement: Scrub depth selection

`[storage] scrub_depth` SHALL accept `deep` (default) or `shallow`, reject other
values `EINVAL`; `SetScrubDepth`/`ScrubConfig.Depth` select behavior. Shallow
SHALL only verify blob existence/open; deep SHALL verify content hash; missing
blobs SHALL be tolerated in both modes.

#### Scenario: Shallow vs deep

**Given** stored blob h1
**When** scrubBlob runs with shallow then deep
**Then** both succeed; missing blob is tolerated; invalid depth returns EINVAL
