# GitHub CodeQL Advisory Analysis

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1548

Add independent CodeQL SAST without replacing existing security gates.

## ADDED Requirements

### Requirement: Advisory CodeQL workflow

The workflow SHALL analyze Go with CodeQL on push/PR/schedule with explicit
workspace module builds and publish SARIF with security-events write; it SHALL
remain advisory and leave Sonar/Dependabot/Pentest unchanged.

#### Scenario: PR and master analysis

**Given** a change under `src/` or Go module files
**When** CodeQL workflow runs
**Then** all `go.work` modules build and CodeQL completes analysis
