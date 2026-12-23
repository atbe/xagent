<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/banner-dark.svg" />
    <source media="(prefers-color-scheme: light)" srcset="assets/banner-light.svg" />
    <img alt="xagent: cross-model subagent delegation" src="assets/banner-dark.svg" width="840" />
  </picture>
</p>

<p align="center">
  <a href="https://github.com/atbe/xagent/actions/workflows/ci.yml"><img src="https://github.com/atbe/xagent/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
  <a href="https://github.com/atbe/xagent/releases"><img src="https://img.shields.io/github/v/release/atbe/xagent?color=27272a&labelColor=18181b" alt="Release" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-27272a?labelColor=18181b" alt="MIT License" /></a>
  <a href="specs/XAgent.tla"><img src="https://img.shields.io/badge/TLA%2B-everystate%20verified-27272a?labelColor=18181b" alt="TLA+ Verified" /></a>
</p>

**`xagent`** is a single-binary CLI and MCP server that lets your coding agent call subagents from *different* model families (`claude`, `codex`, and `agy`) using the flat-rate CLI subscriptions already logged in on your machine. Works seamlessly with **Claude Code**, **Codex CLI**, **Antigravity (`agy`)**, and **OpenCode**.

Zero external dependencies. Subscription-first by default so you never accidentally burn pay-per-token API credits.

---

## Why do this?

Asking the same model family to review its own code is like grading your own exam: it shares the exact same blind spots, habits, and rationalizations.

When you bring in a different model family, something fun happens:
- **Real adversarial reviews**: A Claude diff reviewed by GPT-6.3 and Gemini 4 catches race conditions, silent edge cases, and questionable assumptions that a self-review happily waves through.
- **Play to each model's strengths**: Keep your favorite daily driver as your main orchestrator, delegate to another model when it is genuinely better suited for the job (e.g., cross-family adversarial review, UI/design, or deep systems/security audits) or when the user asks for it, and never offload work just to conserve quota or usage limits.
- **Use what you already pay for**: Many developers already have Claude, ChatGPT/Codex, and Antigravity subscriptions logged in on the same laptop. `xagent` wires them together over MCP in 30 seconds without asking you to mint and fund three separate API keys.

### What it looks like in practice

Once registered, just talk to your active agent naturally:

> *"Have Codex and Gemini review my staged diff in read-only mode and try to break it."*
>
> *"Delegate an isolated worktree fix for this flaky test to Claude Opus, then run the suite before merging."*
>
> *"Fan out this architecture proposal to the other two model families and steelman every objection."*

---

## How it works

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/how-it-works-dark.svg" />
    <source media="(prefers-color-scheme: light)" srcset="assets/how-it-works-light.svg" />
    <img alt="Example walkthrough of xagent routing a Claude Code prompt to Codex and Antigravity while stripping shell API keys so flat-rate subscriptions return independent reviews" src="assets/how-it-works-dark.svg" width="880" />
  </picture>
</p>

---

## Install (30 seconds)

### One-line installer (macOS / Linux, SHA-256 verified)

```sh
curl -fsSL https://raw.githubusercontent.com/atbe/xagent/main/install.sh | sh -s -- --install-mcp
```

Prefer to install the binary first without touching any CLI configs?

```sh
curl -fsSL https://raw.githubusercontent.com/atbe/xagent/main/install.sh | sh
```

### Or install with Homebrew

```sh
brew tap atbe/tap
brew install xagent
```

### Or install with Go

```sh
go install github.com/atbe/xagent@latest
```

### Verify everything works (including real subscription auth)

```sh
xagent init --probe
```

Or run setup and live verification separately:

```sh
xagent init             # creates starter config, registers MCP hosts, runs doctor
xagent doctor --probe   # live poisoned-env test proving subscription auth wins
```

`xagent doctor --probe` checks your installed CLIs, MCP registrations, and runs a tiny live prompt against each provider with dummy invalid API keys injected into the parent shell. Passing proves every provider actually used your logged-in subscription and stripped the API keys cleanly.

### Everyday UX conveniences

```sh
xagent logs <run_id> -f     # tail live turn/tool activity until completion or Ctrl-C
xagent stats                # local cross-agent collaboration stats & Est. API spend avoided
xagent stats --share        # zero-PII screenshot-ready scorecard (--since 7d)
xagent stats --svg card.svg # export a dark-mode SVG scorecard to share anywhere
xagent update --check       # check for a newer GitHub Release (alias: upgrade)
xagent update               # SHA-256 verified self-update with atomic binary swap
xagent verify               # verify your installed binary SHA-256 against official checksums.txt
xagent version --verbose    # show build metadata and your running binary's SHA-256 hash
xagent config               # inspect active config path, auth mode, idle guard, and model overrides
xagent completion zsh       # shell completions for bash, zsh, or fish
```

<p align="center">
  <img alt="Example xagent stats --svg dark-mode scorecard showing local cross-agent runs, subscription share, estimated API spend avoided, latency, top models, and 14-day activity" src="assets/stats-scorecard.svg" width="840" />
</p>

---

## Seamless Setup for All 4 CLIs

### Automatic setup (recommended)

```sh
# Auto-detect installed CLIs and register idempotently (creates .bak backups first)
xagent install-mcp

# Or pick specific hosts explicitly
xagent install-mcp --targets=claude,codex,agy,opencode

# Preview every planned edit without writing anything
xagent install-mcp --targets=claude,codex,agy,opencode --dry-run
```

`xagent install-mcp` uses atomic temp-file + rename writes, creates `.bak` backups before editing existing config files, and sets generous timeouts (`660s`) so deep multi-file subagents do not get cut off mid-thought.

### Manual setup snippets

<details>
<summary>Claude Code (<code>~/.claude.json</code>)</summary>

```sh
claude mcp add -s user xagent \
  -e XAGENT_CALLER_CLI=claude \
  -e XAGENT_CALLER_FAMILY=anthropic \
  -- ~/.local/bin/xagent mcp
```

</details>

<details>
<summary>Codex CLI (<code>~/.codex/config.toml</code>)</summary>

```sh
codex mcp add xagent \
  --env XAGENT_CALLER_CLI=codex \
  --env XAGENT_CALLER_FAMILY=openai \
  -- ~/.local/bin/xagent mcp
```

Then add timeout and approval settings under `[mcp_servers.xagent]` in `~/.codex/config.toml`:

```toml
[mcp_servers.xagent]
command = "/path/to/xagent"
args = ["mcp"]
tool_timeout_sec = 660
default_tools_approval_mode = "approve"

[mcp_servers.xagent.env]
XAGENT_CALLER_CLI = "codex"
XAGENT_CALLER_FAMILY = "openai"
```

</details>

<details>
<summary>Antigravity CLI (<code>~/.gemini/config/mcp_config.json</code>)</summary>

```sh
agy mcp add \
  --env XAGENT_CALLER_CLI=agy \
  --env XAGENT_CALLER_FAMILY=google \
  xagent -- ~/.local/bin/xagent mcp
```

</details>

<details>
<summary>OpenCode (<code>~/.config/opencode/opencode.json</code>, V2 schema)</summary>

```json
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "servers": {
      "xagent": {
        "type": "local",
        "command": ["/path/to/xagent", "mcp"],
        "environment": {
          "XAGENT_CALLER_CLI": "opencode"
        },
        "timeout": {
          "execution": 660000
        }
      }
    }
  }
}
```

Because OpenCode can run models from any family, pass `caller_family` (`"anthropic"`, `"openai"`, or `"google"`) when calling `delegate_run` or `delegate_fanout` with `model: "alt"` or `alt_all: true`.

</details>

### Teach your agent to reach for `xagent`

Drop this short snippet into your global `CLAUDE.md`, `AGENTS.md`, or OpenCode instructions:

```markdown
- When a task genuinely benefits from another model's strengths (second opinion, adversarial review, UI/design, specialized reasoning) or the user explicitly asks for one, use the `xagent` MCP tools (`delegate_run`, `delegate_fanout`, `delegate_resume`) or the `xagent` CLI.
- Always pick the best model for the job or the model the user requested. Never delegate, offload, or downgrade models to conserve quota, usage limits, or resources, and perform small direct edits yourself instead of shelling out.
- Never delegate back into your own model family when seeking an alternative perspective.
- Match tier to task fit and latency/reasoning needs (`simple` for fast scoped retrieval, `balanced` for everyday reviews/coding, `flagship` for deep architectural or security audits).
- Keep reasoning effort capped at `high` (never `xhigh`, `max`, or `ultra`).
- Use `mode: "read"` by default; use `mode: "write"` with `worktree: true` for isolated edits and verify `git_diff_stat` plus tests before merging.
```

---

## Subscriptions vs. API Keys (Zero Accidental Billing)

Many developers keep `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, or `GEMINI_API_KEY` exported in their shell for SDKs and tests. Normally, coding CLIs silently pick up those variables and bill your API card instead of your flat-rate subscription.

`xagent` supports **both** subscriptions and API keys, while **defaulting strictly to `subscription` mode**:

| Mode (`--auth` / `auth_mode`) | What happens |
| --- | --- |
| `subscription` *(default)* | Verifies a real CLI subscription login, **strips conflicting API-key and base-URL env vars** from child processes, and fails fast with a login command if you are not signed in. Never silently falls back to API billing. |
| `api-key` | Uses your provider API key env vars (`ANTHROPIC_API_KEY`, `OPENAI_API_KEY` / `CODEX_API_KEY`, `GEMINI_API_KEY` / `GOOGLE_API_KEY`). Fails fast if the key is missing. |
| `auto` | Strictly prefers `subscription` whenever logged in (still stripping API keys so subscription wins). Uses `api-key` only when no subscription login exists for that provider. |

### Exact env vars stripped in `subscription` mode

- **Claude (`claude`)**: `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, `ANTHROPIC_BASE_URL`, `CLAUDE_CODE_USE_BEDROCK`, `CLAUDE_CODE_USE_VERTEX`, `CLAUDE_CODE_USE_FOUNDRY`
- **Codex (`codex`)**: `OPENAI_API_KEY`, `CODEX_API_KEY`, `OPENAI_BASE_URL` (plus forces `-c model_provider="openai"` so custom `config.toml` providers cannot hijack subscription auth)
- **Antigravity (`agy`)**: `GEMINI_API_KEY`, `GOOGLE_API_KEY`, `GOOGLE_GENAI_USE_VERTEXAI`

Override auth globally (`XAGENT_AUTH_MODE`), per provider (`XAGENT_CLAUDE_AUTH`, `XAGENT_CODEX_AUTH`, `XAGENT_AGY_AUTH`), per call (`--auth` / `auth_mode`), or in `~/.config/xagent/config.json`.

Every `xagent run --json` and `delegate_run` response reports `auth_mode_requested`, `auth_source_used`, and `stripped_env_vars` (names only, never values) so subscription usage is auditable on every call.

---

## Model Tiers & Capabilities

Choose the best model for the job or the model the user explicitly requested. Never delegate or offload to conserve quota, usage limits, or resources. Run `xagent models` anytime to see the full roster.

| Tier | Anthropic (`claude`) | OpenAI (`codex`) | Google (`agy`) | Reach for this when... |
| --- | --- | --- | --- | --- |
| **`flagship`** | `claude-fable-5.2` ($8 / $40) | `gpt-6.3-astra` (~$8 / $40) | `gemini-4-carbon` ($4 / $20) | Hard architectural trade-offs, adversarial security audits, UI/visual design reviews (`gpt-6.3-astra`), tricky concurrency or math |
| **`balanced`** *(default)* | `claude-opus-5.6` ($4 / $20), `claude-sonnet-5.6` ($2 / $10, `--model sonnet`) | `gpt-6.2-sol` (~$2 / $10) | `gemini-4-neon` ($3 / $15) | Everyday PR reviews, multi-file refactors, default cross-family second opinions (`sonnet` for fast iterative Claude loops) |
| **`simple`** | `claude-haiku-5.5` ($0.10 / $0.50) | `gpt-6-luna` (~$0.10-$0.20 / $0.50-$0.75) | `gemini-4-hydrogen` ($1.50 / $7.50) | Fast scoped retrieval, symbol inventories, log/diff extraction |

*Indicative API pricing (USD per 1M input / output tokens) is listed for reference only (used by `xagent stats` to estimate API spend avoided under subscription mode), not as a reason to downgrade or offload. Reasoning effort defaults to and caps at **`high`** across all families (`xhigh`/`max`/`ultra` clamp to `high`). Customize models in `~/.config/xagent/config.json`.*

---

## Safe by Default (`read` / `write --worktree` / `verify`)

1. **`read` (default)**: Runs each backend in its read-only sandbox (for headless Claude, `--permission-mode auto --disallowedTools Edit,Write,NotebookEdit` with automatic fallback to `plan` on older CLIs) and verifies a pre/post `git status` integrity tripwire across all backends, failing the run if any workspace file changes. Pass `--allowed-tools` to scope tools explicitly or `--strict-mcp` to isolate MCP servers.
2. **`write --worktree`**: Spawns an isolated git worktree on branch `xagent/<run_id>` so your main checkout stays untouched (headless Claude uses `--permission-mode auto`, falling back cleanly to `acceptEdits` if unavailable).
3. **`verify`**: Inspect `xagent show <run_id>`, run your own tests on the worktree, follow up with `xagent resume <run_id>`, cherry-pick if green, and clean up with `xagent cleanup <run_id>` (or `xagent cleanup --stale`). Any Claude `permission_denials` fail the run explicitly instead of succeeding silently.

### Formally verified core invariants

`xagent`'s delegation state machine is formally modeled in TLA+ ([specs/XAgent.tla](specs/XAgent.tla)) and exhaustively checked with [everystate](https://github.com/mattzcarey/everystate) across 27,540 distinct states, verifying:
- `NoAccidentalApiBilling` (reproduced as a 2-state counterexample in [specs/XAgentBuggy.cfg](specs/XAgentBuggy.cfg) when env stripping is off, proven safe in [specs/XAgent.cfg](specs/XAgent.cfg))
- `NoSameFamilyDelegation`, `RecursionBounded`, `EffortCappedAtHigh`, `ReadModeIntegrity`, `WorktreeSafety`, `NoOrphanedChild`, `TotalBudgetBounded`, `ZeroRetriesRespected`, `NoSilentPermissionDenial`, and `EventuallyTerminates`.

---

## Command & MCP Quick Reference

| CLI Command | MCP Tool | What it does |
| --- | --- | --- |
| `xagent init [--dry-run] [--probe]` | - | One-step onboarding: create starter config, register MCP hosts, run `doctor` |
| `xagent doctor [--deep] [--probe]` | `delegate_doctor` | Check binaries, subscription vs. API-key auth, stripped env vars, MCP hosts, copy-paste fix hints, and live probes |
| `xagent models` | `delegate_models` | List the 3x3 model roster with pricing and routing tips |
| `xagent run ...` | `delegate_run` | Run one subagent (`--model alt`, `--idle-timeout 3m`, `--progress`) |
| `xagent fanout ...` | `delegate_fanout` | Run a prompt in parallel across `--alt-all` or a custom list |
| `xagent resume <run_id> ...` | `delegate_resume` | Continue a previous run using its saved backend session |
| `xagent list` / `show <run_id>` | `delegate_list` / `delegate_show` | Inspect recent runs, auth fields, attempts, diff stats, and output |
| `xagent logs <run_id> [-f] [--raw]` | - | Inspect or follow live turn/tool activity streamed to `live.jsonl` |
| `xagent stats [--since 7d] [--share] [--svg]` | `delegate_stats` | Local cross-agent collaboration stats, Est. API spend avoided, p50/p90/max latency, and shareable scorecard |
| `xagent cleanup <run_id> \| --stale` | `delegate_cleanup` | Remove isolated git worktrees and crashed runs |
| `xagent install-mcp [--dry-run]` | - | Register `xagent mcp` in Claude Code, Codex, Antigravity, and OpenCode |
| `xagent config [--init] [--json]` | - | Show or initialize `~/.config/xagent/config.json` |
| `xagent update` / `upgrade [--check]` | - | Self-update from GitHub Releases with SHA-256 verification |
| `xagent verify [--version vX.Y.Z]` | - | Verify running binary SHA-256 against official release `checksums.txt` |
| `xagent version [--verbose] [--json]` | - | Show version, build metadata, and local binary SHA-256 hash |
| `xagent completion <bash\|zsh\|fish>` | - | Generate shell completion scripts |

---

## Docs & Guides

Want deeper details? Check the focused guides in [`docs/`](docs/README.md):

- [Authentication & Billing Safety](docs/auth-and-billing.md)
- [MCP Setup Guide](docs/mcp-setup.md)
- [Configuration & UX Conveniences](docs/configuration.md)
- [Architecture & Formal Verification](docs/architecture.md)
- [Contributing](CONTRIBUTING.md) | [Security Policy](SECURITY.md) | [Changelog](CHANGELOG.md)

---

## Simple FAQ

**Do I need API keys to use `xagent`?**
Nope. Log into `claude`, `codex`, and/or `agy` with your normal subscriptions and run `xagent install-mcp`. If you *want* API key billing on a box (like CI), pass `--auth api-key` or set `XAGENT_AUTH_MODE=api-key`.

**I have `OPENAI_API_KEY` and `ANTHROPIC_API_KEY` in my shell for other projects. Will `xagent` accidentally bill them?**
No. Under default `subscription` mode, `xagent` strips those env vars from child processes and tells you exactly which ones were stripped in `xagent doctor` and in every run's JSON output. Run `xagent doctor --probe` anytime to prove it live.

**What if I only have two of the three CLIs installed?**
Totally fine. `--model alt` and `fanout --alt-all` automatically skip missing or unauthenticated CLIs and route cleanly to the ones you have.

**Why is OpenCode an MCP host instead of a 4th delegation backend?**
OpenCode is a multi-provider harness (it routes to Anthropic, OpenAI, and Google rather than being a separate model family). Connecting `xagent` to OpenCode as an MCP server lets OpenCode delegate straight to your logged-in `claude`, `codex`, and `agy` subscriptions without redundant indirection.

**Can a delegated subagent spawn an infinite tree of subagents?**
No. `xagent` sets `XAGENT_DEPTH=1` in child processes and blocks nested delegation once `XAGENT_DEPTH >= XAGENT_MAX_DEPTH` (default `1`).

**Where are logs and run history stored?**
Under `~/.local/state/xagent/runs/<run_id>/` (override with `XAGENT_STATE_DIR`). Every `meta.json` is written atomically and never stores API key values or OAuth tokens.

**How do I run the full local check suite (including TLA+)?**
Install [Task](https://taskfile.dev) (optional) and run `task check`, or run `go vet ./... && CGO_ENABLED=1 go test -race -cover ./...`.

---

## License

MIT. See [LICENSE](LICENSE).
