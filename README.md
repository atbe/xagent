# xagent

Delegate subagents across Anthropic, OpenAI, and Google model families using your existing logged-in CLI accounts (`claude`, `codex`, and `agy`), with zero extra API keys required and first-class MCP integration for **Claude Code**, **Codex CLI**, **Antigravity (`agy`)**, and **OpenCode**.

Single static Go binary. Zero external dependencies. Subscription-first by default so you never trigger unexpected API billing.

## Architecture

```mermaid
flowchart LR
    subgraph Hosts["MCP / CLI Hosts"]
        CC["Claude Code (claude)"]
        CX["Codex CLI (codex)"]
        AG["Antigravity (agy)"]
        OC["OpenCode (opencode)"]
    end

    XA["xagent (CLI & stdio MCP server)<br/>- Alternative-family routing<br/>- Subscription env isolation<br/>- Universal high effort cap<br/>- Retries, fallback & worktrees"]

    subgraph Backends["Logged-in CLI Backends"]
        B1["Anthropic via claude"]
        B2["OpenAI via codex"]
        B3["Google via agy"]
    end

    CC --> XA
    CX --> XA
    AG --> XA
    OC --> XA

    XA --> B1
    XA --> B2
    XA --> B3
```

> **Why is OpenCode an MCP host rather than a 4th delegation backend?**
> OpenCode routes across Anthropic, OpenAI, and Google providers rather than representing its own distinct model family. Registering `xagent` as an OpenCode MCP server lets OpenCode delegate directly to your logged-in `claude`, `codex`, and `agy` subscriptions without redundant indirection.

## Install

### Option 1: One-line installer (macOS / Linux, SHA-256 verified)

```sh
curl -fsSL https://raw.githubusercontent.com/atbe/xagent/main/install.sh | sh
```

Install and automatically register `xagent` MCP in all detected CLIs in one step:

```sh
curl -fsSL https://raw.githubusercontent.com/atbe/xagent/main/install.sh | sh -s -- --install-mcp
```

Set `XAGENT_INSTALL_DIR` to change the install path (defaults to `~/.local/bin`).

### Option 2: Go install

```sh
go install github.com/atbe/xagent@latest
```

### Option 3: Build from source

```sh
git clone https://github.com/atbe/xagent.git
cd xagent
go build -o ~/.local/bin/xagent .
```

## Quick Start

1. Log in to whichever provider CLIs you want to delegate to:
   - Anthropic: `claude auth login`
   - OpenAI: `codex login`
   - Google: `agy`
2. Register the `xagent` MCP server across your installed CLIs:
   ```sh
   xagent install-mcp
   ```
3. Verify binaries, MCP registration, and live subscription auth (even with API keys in your shell):
   ```sh
   xagent doctor --probe
   ```

## Seamless Setup for All 4 CLIs

### Automatic setup (recommended)

```sh
# Auto-detect installed CLIs and register idempotently (backs up configs before editing)
xagent install-mcp

# Or target specific hosts explicitly
xagent install-mcp --targets=claude,codex,agy,opencode

# Preview every planned command/file change without writing
xagent install-mcp --targets=claude,codex,agy,opencode --dry-run
```

`xagent install-mcp` uses atomic temp-file + rename writes, creates `.bak` backups before editing existing config files, and configures safe timeouts for long-running subagents (660s for Codex and OpenCode).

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

Then add timeout and non-interactive approval settings under `[mcp_servers.xagent]` in `~/.codex/config.toml`:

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

Because OpenCode can run models from any family, pass `caller_family` (e.g., `"anthropic"`, `"openai"`, or `"google"`) when calling `delegate_run` or `delegate_fanout` with `model: "alt"` or `alt_all: true`.

</details>

### Teaching your agent to use `xagent` (`CLAUDE.md` / `AGENTS.md`)

Drop this short rule into your global `CLAUDE.md`, `AGENTS.md`, or OpenCode instructions:

```markdown
- When asked for a second opinion, adversarial review, or cross-model delegation, use the `xagent` MCP tools (`delegate_run`, `delegate_fanout`, `delegate_resume`) or the `xagent` CLI.
- Never delegate back into your own model family when seeking an alternative perspective.
- Match tier to task complexity (`simple` for scoped retrieval, `balanced` for reviews/coding, `flagship` for deep architectural or security audits).
- Keep reasoning effort capped at `high` (never `xhigh`, `max`, or `ultra`).
- Use `mode: "read"` by default; use `mode: "write"` with `worktree: true` for isolated edits and verify `git_diff_stat` plus tests before merging.
```

## Subscription vs API Key Auth (No Accidental Billing)

Many developers keep `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, or `GEMINI_API_KEY` exported in their shell for SDKs and test scripts. Without isolation, coding CLIs can silently pick up those variables and bill your API account instead of your flat-rate CLI subscription.

`xagent` solves this by supporting **both** subscriptions and API keys while **defaulting strictly to `subscription` mode**:

| Mode (`--auth` / `auth_mode`) | Behavior |
| --- | --- |
| `subscription` **(default)** | Verifies a real CLI subscription login, **strips conflicting API-key and provider-override env vars** from the child process, and fails fast with an actionable login command if no subscription login exists. Never silently falls back to API billing. |
| `api-key` | Uses your provider API key env vars (`ANTHROPIC_API_KEY`, `OPENAI_API_KEY` / `CODEX_API_KEY`, `GEMINI_API_KEY` / `GOOGLE_API_KEY`). Fails fast if the required key is missing. |
| `auto` | Strictly prefers `subscription` whenever a valid subscription login is present (still stripping API keys so subscription wins). Uses `api-key` only when no subscription login exists for that provider. |

### Exact env vars stripped under `subscription` mode

- **Claude (`claude`)**: `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, `ANTHROPIC_BASE_URL`, `CLAUDE_CODE_USE_BEDROCK`, `CLAUDE_CODE_USE_VERTEX`, `CLAUDE_CODE_USE_FOUNDRY`
- **Codex (`codex`)**: `OPENAI_API_KEY`, `CODEX_API_KEY`, `OPENAI_BASE_URL` (and passes `-c model_provider="openai"` so custom `config.toml` providers cannot hijack subscription auth)
- **Antigravity (`agy`)**: `GEMINI_API_KEY`, `GOOGLE_API_KEY`, `GOOGLE_GENAI_USE_VERTEXAI`

### Configuring auth mode

Precedence (highest to lowest):
1. CLI flag `--auth <mode>` or MCP parameter `auth_mode`
2. Per-provider env var: `XAGENT_CLAUDE_AUTH` / `XAGENT_ANTHROPIC_AUTH`, `XAGENT_CODEX_AUTH` / `XAGENT_OPENAI_AUTH`, `XAGENT_AGY_AUTH` / `XAGENT_GOOGLE_AUTH`
3. Global env var: `XAGENT_AUTH_MODE`
4. Optional config file `~/.config/xagent/config.json` (`"auth_mode"`)
5. Default: `subscription`

### Verifying subscription usage with 100% confidence

Every `xagent run --json` and `delegate_run` response includes auditable auth fields (env var **names only**, never values):

```json
{
  "auth_mode_requested": "subscription",
  "auth_source_used": "subscription",
  "stripped_env_vars": ["ANTHROPIC_API_KEY"]
}
```

Run a live behavioral proof across all three providers at any time:

```sh
ANTHROPIC_API_KEY=sk-ant-invalid OPENAI_API_KEY=sk-invalid GEMINI_API_KEY=invalid \
  xagent doctor --probe
```

`--probe` sends a minimal read-only prompt to each provider under your active auth mode (injecting dummy invalid API keys if none are set), proves the keys were stripped from each child process, and confirms every provider succeeded via its real subscription.

## Model Routing & Cost Tiers

Match model tier to task complexity. Run `xagent models` to inspect the full roster.

| Tier | Anthropic (`claude`) | OpenAI (`codex`) | Google (`agy`) | Best For |
| --- | --- | --- | --- | --- |
| **`flagship`** | `claude-fable-5.2` ($8 / $40) | `gpt-6.2-astra` (~$8 / $40) | `gemini-4-carbon` ($4 / $20) | Deep architectural trade-offs, adversarial security audits, hard math/systems reasoning |
| **`balanced`** *(default)* | `claude-opus-5.5` ($4 / $20) | `gpt-6.2-sol` (~$2 / $10) | `gemini-4-neon` ($3 / $15) | Daily coding, PR reviews, multi-file refactors, default cross-family second opinions |
| **`simple`** | `claude-haiku-5.5` ($0.10 / $0.50) | `gpt-6-luna` (~$0.10-$0.20 / $0.50-$0.75) | `gemini-4-hydrogen` ($1.50 / $7.50) | Tightly scoped retrieval, log/diff extraction, symbol inventories, narrow well-specified edits |

*Prices shown are indicative USD per 1M input / output tokens for relative cost intuition.*

### Universal `high` Thinking Cap

`xagent` defaults and caps reasoning effort at **`high`** across all three model families (`low`, `medium`, `high`). Any higher requested effort (`xhigh`, `max`, `ultra`) is automatically clamped to `high` to keep latency and quota consumption predictable.

### Optional Model Customization

You can override default models or add custom models in `~/.config/xagent/config.json` (or `$XAGENT_CONFIG`):

```json
{
  "auth_mode": "subscription",
  "models": [
    {
      "canonical": "my-custom-codex",
      "family": "openai",
      "tier": "balanced",
      "primary_backend": "codex",
      "native_id": "gpt-6.2-sol",
      "default_effort": "high",
      "aliases": ["my-codex"]
    }
  ]
}
```

User-configured models still inherit the universal `high` thinking cap.

## Least-Privilege Execution Workflow (`read` / `write` / `verify`)

1. **`read` (default, read-only)**:
   - Runs each backend in its read-only sandbox (`claude --permission-mode plan`, `codex --sandbox read-only`, `agy --sandbox` with `write_file`/`edit_file` denied).
   - On Linux hosts where AppArmor restricts unprivileged user namespaces (`apparmor_restrict_unprivileged_userns=1`), `xagent` self-heals Codex read runs with a read-only system guard plus a pre/post `git status` integrity tripwire that fails the run if any file changes.
   ```sh
   xagent fanout --alt-all --tier balanced --mode read \
     --prompt "Review the staged diff for race conditions and edge cases."
   ```
2. **`write` with `--worktree` (isolated edits)**:
   - Creates a fresh git worktree and branch `xagent/<run_id>` so your working tree is never touched directly.
   ```sh
   xagent run --model gpt-6.2-sol --mode write --worktree \
     --prompt "Fix the nil dereference in parser.go and add a regression test." --json
   ```
3. **`verify` (inspect, test, merge, clean up)**:
   - Inspect the diff (`xagent show <run_id>`), run your test suite against the worktree or branch, cherry-pick/merge if it passes, and clean up:
   ```sh
   xagent resume <run_id> --prompt "Add a test case for empty stdin."
   xagent cleanup <run_id>        # or: xagent cleanup --stale
   ```

## CLI & MCP Reference

| CLI Command | MCP Tool | Description |
| --- | --- | --- |
| `xagent doctor [--deep] [--probe] [--auth ...]` | `delegate_doctor` | Inspect binaries, subscription vs API-key auth, stripped env vars, MCP hosts, and run live probes |
| `xagent models` | `delegate_models` | List the 3x3 model roster with pricing and guidance |
| `xagent run ...` | `delegate_run` | Run a single delegated subagent (`--model alt` or specific model) |
| `xagent fanout ...` | `delegate_fanout` | Run a prompt in parallel across multiple models or `--alt-all` |
| `xagent resume <run_id> ...` | `delegate_resume` | Continue a previous run using its saved backend session |
| `xagent list` | `delegate_list` | List recent runs and their statuses |
| `xagent show <run_id>` | `delegate_show` | Inspect full metadata, auth details, attempts, diff stat, and output |
| `xagent cleanup <run_id> \| --stale` | `delegate_cleanup` | Remove isolated git worktrees and clean crashed runs |
| `xagent install-mcp [--targets=...] [--dry-run]` | - | Idempotently register `xagent mcp` in Claude Code, Codex, Antigravity, and OpenCode |

## Frequently Asked Questions

**Does `xagent` require API keys?**
No. By default (`--auth subscription`), `xagent` runs strictly through your logged-in `claude`, `codex`, and `agy` subscriptions and actively strips conflicting API-key env vars so your API balance is never touched. If you prefer API billing, pass `--auth api-key` or `--auth auto`.

**What happens if I only have two of the three CLIs installed?**
`xagent` automatically routes `--model alt` and `fanout --alt-all` only to backends that are installed and authenticated. Missing CLIs are skipped cleanly.

**Can a delegated subagent recursively spawn another `xagent`?**
No. `xagent` sets `XAGENT_DEPTH=1` in child processes and blocks nested delegation when `XAGENT_DEPTH >= XAGENT_MAX_DEPTH` (default `1`).

**Where are run logs and artifacts stored?**
Each run saves `meta.json`, `prompt.md`, `output.md`, `raw.stdout`, and `stderr.log` under `~/.local/state/xagent/runs/<run_id>/` (override with `XAGENT_STATE_DIR`). `meta.json` is written atomically and never contains API key values or OAuth tokens.

**How does self-healing fallback work?**
Transient faults (HTTP 429/529, timeouts, connection resets, live CLI updates) retry with backoff and re-resolve binaries. If a candidate still fails, `xagent` falls back within the *same* model family (alternate backend or sibling model) without ever crossing back into the caller's own family. Pass `--no-fallback` to disable.

## License

MIT. See [LICENSE](LICENSE).
