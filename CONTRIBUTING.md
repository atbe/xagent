# Contributing to xagent

Thanks for helping improve `xagent`.

## Development Setup

Requirements: Go 1.24+ (zero external module dependencies).

```sh
git clone https://github.com/atbe/xagent.git
cd xagent
go vet ./...
CGO_ENABLED=1 go test -race -v ./...
go build -o xagent .
```

## Design Principles

1. **Zero external dependencies**: Keep `xagent` pure Go standard library so builds stay fast and auditable.
2. **Subscription-first safety**: Default to `subscription` auth and strictly strip conflicting API-key environment variables so users are never surprised by unexpected API charges.
3. **Never leak secrets**: Only log or return environment variable *names*, never values or tokens.
4. **Universal `high` thinking cap**: Keep reasoning effort capped at `high` across all model families.
5. **Atomic and idempotent**: Config edits and state persistence must back up before modifying and write via temp-file + rename.

## Pull Requests

- Create a topic branch from `main`.
- Include unit tests for any new CLI flags, auth rules, parsers, or MCP host installers.
- Verify `go vet ./...` and `CGO_ENABLED=1 go test -race ./...` pass before opening a PR.
