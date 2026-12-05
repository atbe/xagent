# Security Policy

## Reporting a Vulnerability

Please do not open a public GitHub issue for security vulnerabilities.

Instead, report security issues via [GitHub Security Advisories](https://github.com/atbe/xagent/security/advisories/new) on `atbe/xagent`.

Include:
- Steps to reproduce the issue
- Affected `xagent` version (`xagent version`) and OS/architecture
- Any relevant redacted logs (never include API keys or OAuth tokens)

## Security Boundaries in xagent

- **No secret storage or logging**: `xagent` never stores API keys or OAuth tokens. It relies on each CLI's existing credential store or user-provided environment variables, and only records environment variable *names* (never values) in `stripped_env_vars` and `doctor` output.
- **Subscription isolation**: Under default `--auth subscription`, conflicting API-key and provider-override env vars are stripped from child process environments.
- **Least-privilege execution**: Delegated runs default to `--mode read` (read-only). Write runs support `--worktree` to isolate changes onto a dedicated `xagent/<run_id>` git branch.
- **Recursion guard**: Child processes receive `XAGENT_DEPTH=1` (with default `XAGENT_MAX_DEPTH=1`) to prevent runaway recursive agent spawning.
- **Path traversal protection**: `run_id` lookups reject `/` and `..` components.
