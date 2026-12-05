# Contributing to xagent

Thanks for wanting to improve `xagent`! This repo intentionally stays **zero external Go dependencies** (Go stdlib only) and prioritizes safety, billing isolation, and crisp UX.

## Quick Local Setup

1. Install Go 1.24+ (and optionally [Task](https://taskfile.dev), [golangci-lint](https://golangci-lint.run), and [everystate](https://github.com/mattzcarey/everystate)).
2. Run the full verification gate:

```sh
task check
```

Or without `task`:

```sh
gofmt -s -l .
go vet ./...
CGO_ENABLED=1 go test -race -count=1 -cover ./...
```

## Guidelines

- **Keep dependencies at zero**: Use the Go standard library only.
- **Prove bug fixes**: Add a regression test (and, for stateful/auth/sandbox invariants, check `specs/XAgent.tla` with `everystate`).
- **Keep coverage >= 70%**: `task cover` checks race-enabled statement coverage automatically.
- **Never log secret values**: Log env var names only (`stripped_env_vars`), never API keys or OAuth tokens.
- **Format & lint cleanly**: `task fmt` and `task lint` must pass with 0 warnings.
