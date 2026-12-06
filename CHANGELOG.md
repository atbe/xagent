# Changelog

All notable changes to `xagent` are documented here.

## Unreleased

- **Fix: agy login detection on keyring builds**: agy 1.5.x keeps its OAuth token in the OS keyring (macOS Keychain), not `~/.gemini/antigravity-cli/antigravity-oauth-token`, so xagent reported a signed-in agy as unauthenticated and refused every Gemini delegation. When the token file is absent, xagent now asks `agy models`, which lists Gemini models only when signed in.

## v0.3.0

- **Local analytics & shareable scorecards (`xagent stats` & MCP `delegate_stats`)**: 100% local analytics aggregated from `~/.local/state/xagent/runs/` (total runs, pass rate, streaks, subscription share, API keys stripped, p50/p90/max latency, target families, top models, cross-family collaboration matrix, 14-day activity sparkline), with `--since`, `--share` (screenshot-ready zero-PII terminal card), `--svg <path>` (exportable dark-mode SVG scorecard), and `--json`.
- **Enriched local run telemetry**: `RunRecord` now also persists `tier`, `prompt_bytes`, `output_bytes`, `is_fanout`, and `is_resume` (backward-compatible with existing run histories).
- **Human-facing README walkthrough visual**: Replaced the generic Mermaid box diagram with custom light/dark SVG walkthrough illustrations (`assets/how-it-works-{dark,light}.svg`).

## v0.2.0

- **Source layout**: Moved implementation and tests into `internal/xagent/` with a thin root `main.go` (preserving `go install github.com/atbe/xagent@latest` and adding automatic `runtime/debug.ReadBuildInfo()` version detection).
- **UX commands**:
  - `xagent upgrade` / `xagent update`: SHA-256 verified self-update from GitHub Releases with atomic executable swap (`--check`, `--version`, `--json`).
  - `xagent verify`: Verifies your running binary's SHA-256 byte-for-byte against official GitHub Release `checksums.txt`.
  - `xagent version --verbose` / `--json`: Prints build metadata, git commit, binary path, and local executable SHA-256 hash.
  - `xagent init`: One-step onboarding (creates starter config, registers MCP hosts, runs `doctor`).
  - `xagent config`: Inspect or initialize `~/.config/xagent/config.json`.
  - `xagent completion <bash|zsh|fish>`: Zero-dependency shell completion scripts.
- **Formal verification**: Added `specs/XAgent.tla` checked with `everystate` across 10,200 distinct states (red counterexample in `XAgentBuggy.cfg`, exhaustive safety + liveness pass in `XAgent.cfg`).
- **Linting, formatting & Taskfile**: Added `.golangci.yml`, `.editorconfig`, full `Taskfile.yaml` (`fmt`, `lint`, `vet`, `test`, `cover`, `model`, `build`, `install`, `cross`, `dist`, `check`), and SHA-pinned `golangci-lint` in CI.
- **Test coverage & bug fix**: Raised `-race` statement coverage from 39.7% to 77%+ and fixed `DetectCaller` to infer family when only `XAGENT_CALLER_CLI` is set.
- **Documentation & artwork**: Added `docs/` guides, light/dark SVG hero banners, `CONTRIBUTING.md`, `SECURITY.md`, issue templates, and refreshed `README.md`.

## v0.1.0

- Initial public release of `xagent` CLI and stdio MCP server with subscription-first auth isolation, live `doctor --probe`, 3x3 model roster, git worktree isolation, and automatic MCP setup for Claude Code, Codex CLI, Antigravity (`agy`), and OpenCode V2.
