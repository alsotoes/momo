# 0166-codeql-advisory-v1

## Status
Proposed

## Confidence
Low

## Context
SonarCloud, golangci-lint, and Pentest were the only static signals; CodeQL
adds an independent Go dataflow/taint SAST signal.

## Decision
- Advisory CodeQL workflow: The workflow SHALL analyze Go with CodeQL on push/PR/schedule with explicit workspace module builds and publish SARIF with security-events write; it SHALL remain advisory and leave Sonar/Dependabot/Pentest unchanged.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1548
- PR: 
- Spec: `openspec/changes/codeql-advisory-v1/`
- Blog: 

