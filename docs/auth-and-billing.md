# Authentication & Billing Safety

`xagent` supports both flat-rate CLI subscriptions and pay-per-token API keys, while **defaulting strictly to `subscription` mode** so you never accidentally trigger API billing.

## Auth Modes & Precedence

Auth mode is resolved in strict order (first non-empty value wins):

1. Explicit CLI flag (`--auth`) or MCP argument (`auth_mode`)
2. Per-provider env var (`XAGENT_CLAUDE_AUTH`, `XAGENT_CODEX_AUTH`, `XAGENT_AGY_AUTH`)
3. Global env var (`XAGENT_AUTH_MODE`)
4. User config (`auth_mode` in `~/.config/xagent/config.json`)
5. Default: `subscription`

| Mode | Behavior |
| --- | --- |
| `subscription` *(default)* | Requires a logged-in CLI subscription. Strips conflicting API-key and custom base-URL env vars from child processes. Fails fast with a login hint if not signed in; never silently falls back to API billing. |
| `api-key` | Uses provider API keys from your environment (`ANTHROPIC_API_KEY`, `OPENAI_API_KEY` / `CODEX_API_KEY`, `GEMINI_API_KEY` / `GOOGLE_API_KEY`). Fails fast if the key is missing. |
| `auto` | Strictly prefers `subscription` when a subscription login exists (still stripping API keys so subscription wins). Uses `api-key` only when no subscription login is present for that backend. |

## Exact Env Vars Stripped in Subscription Mode

- **Claude (`claude`)**: `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, `ANTHROPIC_BASE_URL`, `CLAUDE_CODE_USE_BEDROCK`, `CLAUDE_CODE_USE_VERTEX`, `CLAUDE_CODE_USE_FOUNDRY`
- **Codex (`codex`)**: `OPENAI_API_KEY`, `CODEX_API_KEY`, `OPENAI_BASE_URL` (plus `-c model_provider="openai"` so custom `config.toml` providers cannot intercept subscription auth)
- **Antigravity (`agy`)**: `GEMINI_API_KEY`, `GOOGLE_API_KEY`, `GOOGLE_GENAI_USE_VERTEXAI`

## Proving Subscription Usage Live

Run:

```sh
xagent doctor --probe
```

Under `subscription` mode, `doctor --probe` intentionally injects fake invalid API keys into the probe parent environment (if you do not already have API keys exported) and executes a minimal `simple`-tier read-only prompt against each installed CLI. A `PASS` proves two things simultaneously:
1. Conflicting API keys were stripped before spawning the child CLI.
2. Your real logged-in subscription authenticated and served the request.

Every run record (`xagent show <run_id>` or `--json`) also persists:
- `auth_mode_requested`
- `auth_source_used` (`subscription` or `api-key`)
- `stripped_env_vars` (variable names only; secret values are never logged or written to disk)

## Troubleshooting Subscription Logins

| CLI | Check login | Sign in |
| --- | --- | --- |
| Claude Code | `claude auth status` | `claude auth login` |
| Codex CLI | `codex login status` | `codex login` |
| Antigravity (`agy`) | `agy models` | `agy` |
