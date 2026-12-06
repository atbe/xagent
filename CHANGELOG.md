# Changelog

All notable changes to `xagent` are documented here.

## v0.3.2

- **Single outer timeout budget & strict `--retries 0`**: Replaced the `Retries == 0 -> 1` sentinel with explicit `RetriesSet` handling so `--retries 0` (CLI and MCP) executes strictly 1 attempt. Enforced a single outer `runCtx` timeout budget across all retries and sibling fallbacks, stopped retrying full wall-clock timeouts, and only retry fast transient errors (`429`, `529`, `502`/`503`/`504`, transport resets) when at least 30s of budget remains.
- **Clean signal handling & process-group termination**: Wrapped `run`, `fanout`, `resume`, `doctor --probe`, and `mcp` in `signal.NotifyContext` (`SIGINT`, `SIGTERM`). Cancelling or timing out sends `SIGTERM` then `SIGKILL` to `-pgid` (eliminating orphaned grandchild processes) and atomically persists `status: "interrupted"` in `meta.json`.
- **Concurrent MCP dispatch & `notifications/cancelled`**: `ServeMCP` now dispatches `tools/call` concurrently with mutex-guarded JSON writes, tracks active request IDs, and honors `notifications/cancelled` by cancelling the in-flight run context and killing `-pgid`.
- **Headless Claude reliability & permission-denial enforcement**:
  - `mode=write` (non-yolo) uses `--permission-mode auto` (falling back cleanly to `acceptEdits` with an explicit warning on older CLIs/plans).
  - `mode=read` uses `--permission-mode auto --disallowedTools Edit,Write,NotebookEdit` (falling back cleanly to `plan` if `auto` is rejected), avoiding headless plan-file side effects and enabling read-only `Bash` commands.
  - Generalized the pre/post `git status` read-only integrity tripwire to all backends (`claude`, `codex`, `agy`) in `mode=read`.
  - Added `--allowed-tools` (CLI, MCP `allowed_tools`, config `allowed_tools`) and opt-in `--strict-mcp` (default `false` so configured MCP servers work by default).
  - Parsed `permission_denials` from Claude JSON output, persisted them on `RunRecord`, and marked runs with any denials as failed (`ok: false`) with an actionable error message.
- **Homebrew Cellar guard for `xagent update`**: Detects binaries under `/opt/homebrew/`, `/home/linuxbrew/`, and `/usr/local/Cellar/` and directs users to `brew upgrade xagent` instead of attempting to overwrite read-only Cellar paths.
- **Formal verification & README scorecard**: Expanded `specs/XAgent.tla` with 4 new safety invariants (`NoOrphanedChild`, `TotalBudgetBounded`, `ZeroRetriesRespected`, `NoSilentPermissionDenial`), exhaustively checked by `everystate` across 27,540 distinct states. Added `assets/stats-scorecard.svg` and embedded it in `README.md`.

## v0.3.1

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
