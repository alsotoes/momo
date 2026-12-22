---
github_issue_id: 1660
github_issue_url: https://github.com/alsotoes/momo/issues/1660
github_issue_title: "fix(lint): reduce momofs storeChildren complexity"
github_issue_state: CLOSED
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:low]
github_pr_id: 1661
---
# Change: MomoFS Store Children Cleanup

**PR:** https://github.com/alsotoes/momo/pull/1661

**Related Issues:** https://github.com/alsotoes/momo/issues/1660

## Why

SonarCloud flags `FS.storeChildren` cognitive complexity 26.

## What Changes

- Extract `childPrefix`, `childSegment` and `addChildEntry` helpers to flatten
  the loop and reduce nesting.
- Preserve direct-file-wins and synthetic directory semantics.
