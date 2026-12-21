# Configuration & UX Conveniences

## User Config File (`~/.config/xagent/config.json`)

Inspect or initialize your config file:

```sh
xagent config --init
xagent config
xagent config --json
```

Override the config location with `XAGENT_CONFIG=/path/to/config.json`.

Example `~/.config/xagent/config.json`:

```json
{
  "auth_mode": "subscription",
  "idle_timeout_sec": 180,
  "models": [
    {
      "canonical": "claude-opus-5.6",
      "family": "anthropic",
      "tier": "balanced",
      "primary_backend": "claude",
      "native_id": "claude-opus-5-6",
      "default_effort": "high",
      "allowed_efforts": ["low", "medium", "high"],
      "sibling_model": "claude-sonnet-5.6"
    }
  ]
}
```

Any user-supplied model config still enforces the universal `high` reasoning-effort cap (`xhigh`, `max`, and `ultra` clamp to `high`).

## Environment Variables

| Variable | Purpose | Default |
| --- | --- | --- |
| `XAGENT_AUTH_MODE` | Global auth mode (`subscription`, `auto`, `api-key`) | `subscription` |
| `XAGENT_CLAUDE_AUTH` | Per-backend override for `claude` | *(inherits global)* |
| `XAGENT_CODEX_AUTH` | Per-backend override for `codex` | *(inherits global)* |
| `XAGENT_AGY_AUTH` | Per-backend override for `agy` | *(inherits global)* |
| `XAGENT_CONFIG` | Path to user config JSON | `~/.config/xagent/config.json` |
| `XAGENT_STATE_DIR` | Directory for run history and worktrees | `~/.local/state/xagent` |
| `XAGENT_MAX_DEPTH` | Max nested delegation depth | `1` |
| `XAGENT_CALLER_CLI` | Caller CLI hint (`claude`, `codex`, `agy`, `opencode`) | *(auto-detected)* |
| `XAGENT_CALLER_FAMILY` | Caller family (`anthropic`, `openai`, `google`) | *(inferred from CLI)* |

## Local Delegation Stats & Shareable Scorecard

All delegation metrics stay 100% local under `~/.local/state/xagent/runs/` (zero telemetry, zero external calls):

```sh
xagent stats                     # full local dashboard (families, models, collab matrix, p50/p90/max, 14d sparkline)
xagent stats --since 7d          # filter by 24h, 7d, 30d, 90d, all, or YYYY-MM-DD
xagent stats --share             # compact, zero-PII screenshot-ready scorecard
xagent stats --svg scorecard.svg # export a dark-mode SVG scorecard for Slack/X/PRs
xagent stats --json              # machine-readable JSON (same payload as MCP delegate_stats)
```

## Self-Update & Binary Hash Verification

Check your version and the SHA-256 hash of your installed executable:

```sh
xagent version --verbose
```

Verify your installed binary byte-for-byte against the official GitHub Release `checksums.txt`:

```sh
xagent verify
xagent verify --version v0.2.0 --json
```

Update to the latest official release with SHA-256 verification and atomic executable replacement (`update` and `upgrade` are aliases):

```sh
xagent update --check
xagent update
xagent upgrade --version v0.2.0
```

## Shell Completions

### Bash

```sh
xagent completion bash > ~/.local/share/bash-completion/completions/xagent
```

### Zsh

```sh
mkdir -p ~/.zsh/completions
xagent completion zsh > ~/.zsh/completions/_xagent
```

### Fish

```sh
xagent completion fish > ~/.config/fish/completions/xagent.fish
```
