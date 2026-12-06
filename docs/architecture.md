# Architecture & Verification

## Code Layout

```text
.
├── main.go                    # Thin CLI entrypoint (forwards ldflags + ReadBuildInfo Version)
├── internal/xagent/           # All implementation & tests (zero external Go dependencies)
│   ├── cli.go                 # Subcommand routing, argument parsing, human/JSON formatting
│   ├── ux.go                  # init, config, and bash/zsh/fish shell completions
│   ├── version.go             # Build metadata and local executable SHA-256 hashing
│   ├── upgrade.go             # Self-update (upgrade/update) and official release hash verify
│   ├── auth.go                # Subscription vs API-key precedence and env stripping
│   ├── backends.go            # CLI discovery, auth checks, MCP registration, live --probe
│   ├── models.go              # 3x3 model roster, tier selection, caller detection, effort cap
│   ├── config.go              # ~/.config/xagent/config.json loader and model merging
│   ├── runner.go              # Subagent execution, idle watchdog, transient retry, fallback, state
│   ├── live.go                # Live JSONL teeing, idle-stall watchdog, progress heartbeat, `xagent logs`
│   ├── parser.go              # JSON/JSONL output parsing across claude, codex, and agy
│   ├── worktree.go            # Isolated git worktree creation, diff summary, and cleanup
│   └── mcp.go                 # Stdio JSON-RPC 2.0 MCP server (8 delegate_* tools)
├── specs/                     # TLA+ formal specification checked with everystate
├── docs/                      # Focused documentation guides
└── assets/                    # Light and dark SVG banners
```

## Delegation Lifecycle

1. **Caller & Model Resolution**: Detects the caller CLI/family, resolves explicit models or `--model alt` / `--alt-all` (excluding the caller's own family), and clamps reasoning effort to `high`.
2. **Depth Guard**: Checks `XAGENT_DEPTH < XAGENT_MAX_DEPTH` (default `1`) before spawning to prevent recursive delegation trees.
3. **Auth Isolation**: Resolves `subscription` / `auto` / `api-key`, verifies login presence, and strips conflicting API-key and custom endpoint env vars in `subscription` mode.
4. **Sandbox / Isolation**:
   - `mode=read`: Runs backend read-only sandboxes (headless Claude uses `--permission-mode auto --disallowedTools Edit,Write,NotebookEdit` with fallback to `plan`) and enforces a pre/post `git status` integrity tripwire across all backends (`claude`, `codex`, `agy`) that fails the run if any workspace file changes.
   - `mode=write --worktree`: Creates an isolated git worktree at `<state_dir>/runs/<run_id>/worktree` on branch `xagent/<run_id>` (headless Claude uses `--permission-mode auto` with fallback to `acceptEdits`).
5. **Self-Healing Execution & Signal Safety**: Enforces one outer timeout budget across all retries and sibling fallbacks, honors `--retries 0` strictly, retries only fast transient errors (`429`, `529`, `502`/`503`/`504`, transport resets) when at least 30s of budget remains, terminates `-pgid` cleanly on `SIGINT`/`SIGTERM`/MCP `notifications/cancelled`, and fails loudly on Claude `permission_denials`.
6. **Atomic State Persistence**: Writes `meta.json` via temp file + rename under `~/.local/state/xagent/runs/<run_id>/` (never storing secret values), persisting `status: "interrupted"` on cancellation.

## Formal Verification (`everystate` TLA+)

The core delegation state machine is specified in [specs/XAgent.tla](../specs/XAgent.tla) and checked exhaustively with [everystate](https://github.com/mattzcarey/everystate) across 27,540 distinct reachable states:

- **Red counterexample (`specs/XAgentBuggy.cfg`)**: Disabling API-key env stripping reproduces a 2-state violation of `NoAccidentalApiBilling` (exit code `12`).
- **Exhaustive pass (`specs/XAgent.cfg`)**: Proves 10 safety invariants (`NoAccidentalApiBilling`, `NoSameFamilyDelegation`, `RecursionBounded`, `EffortCappedAtHigh`, `ReadModeIntegrity`, `WorktreeSafety`, `NoOrphanedChild`, `TotalBudgetBounded`, `ZeroRetriesRespected`, `NoSilentPermissionDenial`) and temporal liveness (`EventuallyTerminates`, exit code `0`).

Run locally:

```sh
task check
```
