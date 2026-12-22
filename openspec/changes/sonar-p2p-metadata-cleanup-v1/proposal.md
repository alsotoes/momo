---
github_issue_id: 1662
github_issue_url: https://github.com/alsotoes/momo/issues/1662
github_issue_title: "fix(lint): reduce metadata replication handler complexity"
github_issue_state: CLOSED
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:low]
github_pr_id: 1663
---
# Change: P2P Metadata Replication Handler Cleanup

**PR:** https://github.com/alsotoes/momo/pull/1663

**Related Issues:** https://github.com/alsotoes/momo/issues/1662

## Why

SonarCloud flags `MetadataRPCProvider.handleReplicateMetadata` cognitive
complexity 31.

## What Changes

- Extract metadata-map decoding and slice conversion helpers plus a reply
  helper.
- Preserve fail-closed missing name/hash rejection, metadata fields and reply
  payload behavior.
