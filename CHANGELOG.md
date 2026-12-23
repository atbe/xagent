# Changelog

All notable changes to `xagent` are documented here.

## v0.4.3

- **Explicit non-conservation delegation policy in MCP, CLI, and model roster**:
  - Added top-level MCP `initialize` `instructions` and tightened `delegate_run`, `delegate_fanout`, and `delegate_models` tool descriptions so connected agents select models strictly by best fit for the job or explicit user instruction, never to conserve quota, usage limits, or resources, and handle small direct edits directly instead of shelling out.
  - Reframed `PreferredModels` guidance (`BestFor`/`AvoidWhen`), CLI help, `README.md`, and `docs/mcp-setup.md` around task capability and latency trade-offs rather than quota/cost conservation.

## v0.4.2

- **Claude Opus 5.6 and Claude Sonnet 5.6**:
  - Updated the default Anthropic balanced model from `claude-opus-5.5` to `claude-opus-5.6` (`claude-opus-5-6`, `$4` in / `$20` out / `$0.20` cache read per 1M), keeping `claude-opus-5.5` / `opus-5.5` aliases backwards-compatible and preserving `agy` fallback via `claude-opus-5-5`.
  - Added `claude-sonnet-5.6` (`claude-sonnet-5-6`, `$2` in / `$10` out / `$0.10` cache read per 1M) as a first-class fast balanced Anthropic model (`--model sonnet` / `anthropic-fast` / `claude-fast`) with `agy` fallback (`claude-sonnet-5-5`) and intra-family sibling fallback between Opus 5.6, Sonnet 5.6, and Haiku 5.5.

## v0.4.0

- **Live streaming & `--idle-timeout` stall watchdog**:
  - Switched headless Claude execution to `--output-format stream-json --verbose`, teeing raw JSONL lines live to `<run_dir>/live.jsonl` and extracting the final `type == "result"` object cleanly while keeping `ParseClaudeJSON` backwards-compatible with single-JSON output. Codex (`--json`) and AGY stdout/stderr also stream live into `live.jsonl`.
  - Added `--idle-timeout` (default `3m` / `180s`, `0` disables; CLI flag, MCP `idle_timeout_sec`, and `config.json` `idle_timeout_sec`) tracking last stdout/stderr byte activity. Kills only genuinely stalled attempts (0 bytes for `idle_timeout`) via `-pgid` reaping, records `idle_stall: true` on the attempt, and retries only when at least 30s of outer budget remains (full wall-clock timeouts still never retry).
- **Live activity logs & TTY progress heartbeat (`xagent logs`, `--progress`)**:
  - Added `xagent logs <run_id> [-f|--follow] [--raw]` to inspect or tail formatted turn/tool activity from `live.jsonl` until `meta.json` reaches a terminal status or `SIGINT`.
  - Added throttled stderr progress heartbeats (e.g., `[1m12s] claude-opus-5.5 | 6 turns | last: Bash`) automatically on TTYs or via `--progress`, suppressed in MCP mode, non-TTY pipes, and `--quiet`.
- **Estimated API spend avoided in `xagent stats`**:
  - Added numeric per-1M input/cached/output pricing on `ModelSpec` matching the 3x3 roster.
  - Computed `est_api_spend_avoided_usd` over subscription-authenticated runs and surfaced it in terminal `xagent stats`, `--share`, `--json`, MCP `delegate_stats`, and the minimalist `RenderStatsSVG` scorecard.
- **Actionable read-only `xagent doctor` remediation hints**:
  - Kept `doctor` strictly read-only (no `--fix` mutation flag) while printing exact copy-paste remediation commands next to any missing CLI, unauthenticated backend, unregistered MCP host, or failed live probe.
- **Homebrew tap release automation**:
  - Added a conditional `homebrew-tap` job to `.github/workflows/release.yml` that updates `Formula/xagent.rb` in `atbe/homebrew-tap` from release `checksums.txt` whenever `HOMEBREW_TAP_TOKEN` is configured.
- **Formal verification**: Expanded `specs/XAgent.tla` with `IdleStallFail` transitions and re-verified with `everystate` (red counterexample on `XAgentBuggy.cfg`, exhaustive 27,540-state pass on `XAgent.cfg`).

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
