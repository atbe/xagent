# Security Policy

## Threat Model & Guarantees

`xagent` spawns local coding agent CLIs (`claude`, `codex`, `agy`) and edits local MCP configuration files on your machine. Its core security and billing guarantees are:

- **Zero accidental API billing**: Under default `subscription` mode, `xagent` strips conflicting API-key and third-party endpoint env vars before spawning child processes.
- **No secret persistence**: Run logs and `meta.json` files record stripped env var *names* only, never secret values or OAuth tokens.
- **SHA-256 release verification**: `install.sh`, `xagent upgrade` (`update`), and `xagent verify` verify release tarballs against published `checksums.txt` before extracting or replacing binaries.
- **Pinned CI dependencies**: GitHub Actions workflows pin third-party actions by immutable commit SHA and use minimal `permissions`.

## Verifying Your Installed Binary

```sh
xagent version --verbose
xagent verify
```

## Reporting a Vulnerability

Please report security issues privately using [GitHub Security Advisories](https://github.com/atbe/xagent/security/advisories/new) instead of opening a public issue. Include reproduction steps, OS/architecture, and `xagent version --verbose` output.
