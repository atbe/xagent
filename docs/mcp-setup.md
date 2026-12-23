# MCP Setup Guide

`xagent` exposes 9 tools over stdio MCP (`xagent mcp`):
`delegate_doctor`, `delegate_models`, `delegate_run`, `delegate_fanout`, `delegate_resume`, `delegate_list`, `delegate_show`, `delegate_stats`, and `delegate_cleanup`.

## One-Step Onboarding

```sh
xagent init
```

`xagent init` creates `~/.config/xagent/config.json` (if missing), registers `xagent mcp` in every detected CLI (`claude`, `codex`, `agy`, `opencode`) with `.bak` backups first, and runs `xagent doctor`.

To register MCP hosts only:

```sh
xagent install-mcp                                    # auto-detect installed hosts
xagent install-mcp --targets=claude,codex,agy,opencode
xagent install-mcp --targets=claude,codex,agy,opencode --dry-run
```

## Host Details

### Claude Code (`~/.claude.json`)

```sh
claude mcp add -s user xagent \
  -e XAGENT_CALLER_CLI=claude \
  -e XAGENT_CALLER_FAMILY=anthropic \
  -- ~/.local/bin/xagent mcp
```

### Codex CLI (`~/.codex/config.toml`)

```sh
codex mcp add xagent \
  --env XAGENT_CALLER_CLI=codex \
  --env XAGENT_CALLER_FAMILY=openai \
  -- ~/.local/bin/xagent mcp
```

Recommended timeout and approval settings under `[mcp_servers.xagent]` (applied automatically by `xagent install-mcp`):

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

### Antigravity CLI (`~/.gemini/config/mcp_config.json`)

```sh
agy mcp add \
  --env XAGENT_CALLER_CLI=agy \
  --env XAGENT_CALLER_FAMILY=google \
  xagent -- ~/.local/bin/xagent mcp
```

### OpenCode (`~/.config/opencode/opencode.json`, V2 schema)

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

Because OpenCode can drive models from any family, pass `caller_family` (`"anthropic"`, `"openai"`, or `"google"`) when invoking `delegate_run` (`model: "alt"`) or `delegate_fanout` (`alt_all: true`).

## Agent Instructions Snippet

Add this to your global `CLAUDE.md`, `AGENTS.md`, or OpenCode instructions so your primary agent knows when and how to call `xagent`:

```markdown
- Use `xagent` (`delegate_run`, `delegate_fanout`, `delegate_resume`) when another model is better suited for the job (second opinion, adversarial review, UI/design, specialized reasoning) or when explicitly instructed by the user.
- Never delegate, offload, or downgrade models to conserve quota, usage limits, or resources, and handle small direct edits yourself instead of shelling out.
- Never delegate back into your own model family when seeking an independent review.
- Pick the tier by task fit (`simple` for fast scoped retrieval, `balanced` for reviews/coding, `flagship` for deep architectural or security audits).
- Cap reasoning effort at `high` (never `xhigh`, `max`, or `ultra`).
- Default to `mode: "read"`. For edits, use `mode: "write"` with `worktree: true` and inspect `git_diff_stat` plus tests before merging.
```
