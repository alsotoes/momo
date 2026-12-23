# Log Injection Sanitization

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1674

Prevent forged log lines from user-controlled values.

## ADDED Requirements

### Requirement: Log values pass a recognized sanitizer

User-controlled names, keys, paths, addresses and errors SHALL be passed
through `common.SanitizeLog` before `log.Printf`, and the sanitizer SHALL remove
CR and LF via `strings.ReplaceAll`.

#### Scenario: CRLF input cannot forge a line

**Given** a value containing `\r`, `\n`, NUL or ANSI escape bytes
**When** it is logged through a sanitized call
**Then** all control bytes are replaced with `_` and no new log line is
produced.
