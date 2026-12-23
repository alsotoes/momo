# No blog post: log injection sanitization

`codeql-log-injection-v1` (#1674) hardens log output sanitization across
user-controlled fields. Existing log text remains unchanged for clean input.
