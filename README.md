**English** | [简体中文](docs/i18n/README.zh-CN.md) | [All languages](docs/i18n/INDEX.md)

# grokbot-cli

A Go CLI client that reuses the signed-in local Grok Bot desktop session.

## Overview

`grokbot` reads local credentials from a signed-in Grok Bot desktop installation so you can manage cloud bot sessions from the terminal: list bots, create or delete sessions, send messages with attachments, wait asynchronously for replies, inspect and resolve option or approval cards, and invoke backend Connect RPC or sandbox gateway endpoints.

Tasks run on the persistent Debian 13 cloud host provided by Grok Bot. See [DESIGN.md](DESIGN.md) for architecture boundaries and [THREAT-MODEL.md](THREAT-MODEL.md) for the security model.

## Quick Start

Build and install on a machine signed in to the Grok Bot desktop app:

```powershell
go build -o bin/grokbot.exe .
# Or install to $GOPATH/bin
go install .
```

Verify your session and proxy settings, then create a temporary bot to send a task and delete it afterward:

```powershell
grokbot whoami
grokbot config
grokbot create TmpCheck "Temporary check"
grokbot send --agent TmpCheck --wait --timeout 180 "Verify the current cloud workspace directory and report the result"
grokbot delete --agent TmpCheck
```

Default `release` builds use the `warn` log level and only print warnings to `stderr` for fallback paths, missing content, token writeback failures, HTTP 403 upload fallback, or wait timeouts/errors. To build a binary that defaults to `debug` logging:

```powershell
go build -ldflags "-X main.buildMode=debug" -o bin/grokbot-debug.exe .
```

## Commands

| Category | Command | Description |
| --- | --- | --- |
| Account & Config | `grokbot whoami` | Show the signed-in email, team ID, and access token expiration (does not wake the cloud host). |
| | `grokbot config [init [--force] \| path]` | Show the active config, display language, log settings, and resolved proxies; generate a default config file or print its path. |
| Host Status | `grokbot box` | Wake the default cloud host and inspect gateway hostname, run state, and cluster info. |
| | `grokbot health` | Check gateway `/health` (wakes the cloud host; exits with code `1` if unhealthy). |
| Sessions | `grokbot agents` (alias `list`) | List all individual bots on the current account (`*` marks the session last selected in the desktop app). |
| | `grokbot create <name> [description]` (alias `new`) | Create a new bot (prefers Temporal sessions when supported by backend capabilities). |
| | `grokbot delete --agent <name-or-id>` | Delete the specified bot (clears backend records for Temporal sessions; clears both backend and gateway records for box sessions). |
| Messaging & Wait | `grokbot send [--agent <name-or-id>] [--attach <path>]... [--reply-to <entry-id> [--quote <quote>]] [--wait] [--timeout <sec>] [<message>]` | Send a message or local attachments; add `--from <sender-bot>` (and `--to <recipient-bot>`) to send between bots (`--attach` and `--quote` are unsupported for bot-to-bot sends). |
| | `grokbot agent-send --from <sender-bot> --to <recipient-bot> [--reply-to <entry-id>] [--wait] [--timeout <sec>] <message>` | Send a message directly from one bot to another. |
| | `grokbot wait [--agent <name-or-id>] [--nonce <nonce>] [--timeout <sec>]` | Wait for the reply matching `<nonce>` or the most recent user message. |
| | `grokbot tail [--agent <name-or-id>] [--limit <count>]` | Show recent transcript entries (default `20`). |
| | `grokbot stop [--agent <name-or-id>]` | Interrupt the currently running turn for the target bot. |
| Approvals & Widgets | `grokbot pending [--agent <name-or-id>]` | List pending option widgets or approval cards. |
| | `grokbot reply [--agent <name-or-id>] [--entry <entry-id>] [--wait] [--timeout <sec>] <option-or-text>` | Respond to a pending option widget (by 1-based index, label, or custom text if allowed). |
| | `grokbot allow [--agent <name-or-id>] [--entry <entry-id>] [--always] [--wait] [--timeout <sec>]` | Approve a pending local tool permission or auto-review card (one-time by default; `--always` approves similar actions persistently). |
| | `grokbot deny [--agent <name-or-id>] [--entry <entry-id>] [--wait] [--timeout <sec>]` | Deny a pending approval request. |
| Raw Calls | `grokbot call [--backend] <command> [--body <JSON>] [--unsafe]` | Invoke a sandbox gateway command or backend `GrokBotService` RPC (writes and high-risk methods require `--unsafe`). |

All commands accept global flags `--config <path>`, `--proxy <proxy>`, `--lang <locale>`, `--debug`, `--log-level <silent|warn|debug>`, and `--json` in any position relative to positional arguments; use `--` before messages starting with `-`. `--agent` can be shortened to `-a`. When omitted, CLI selects the desktop app's last-selected bot (or the sole bot if only one exists); otherwise it exits with an error rather than guessing.

## Display Language (i18n)

CLI help, output text, desktop-mirrored approval card titles/summaries, error messages, and `config init` comments support 32 languages: `en`, `zh-CN`, `zh-TW`, `bn`, `cs`, `da`, `de`, `el`, `es`, `fi`, `fr`, `hi`, `hu`, `it`, `ja`, `ko`, `mr`, `nb`, `nl`, `pl`, `pt`, `pt-PT`, `ru`, `sl`, `sv`, `ta`, `te`, `th`, `tr`, `uk`, `ur`, `vi`.

Language resolution precedence:

1. `--lang <locale>`
2. `GROKBOT_LANG` environment variable
3. `lang` field in `config.toml`
4. OS display language (checks POSIX locale env vars `LC_ALL`, `LANGUAGE`, `LC_MESSAGES`, `LANG` on all platforms; on Windows also queries `GetUserPreferredUILanguages` / `GetUserDefaultLocaleName` unless overridden by `LC_ALL=C` or `POSIX`)
5. Fallback to `en`

Notes:
- Passing `"auto"` in `--lang`, `GROKBOT_LANG`, or `config.toml` skips remaining explicit overrides and falls back to OS detection (and `en` if the OS locale is not in the 32 supported languages).
- An invalid explicit locale value in `--lang`, `GROKBOT_LANG`, or `config.toml` returns an error immediately instead of falling back silently.
- Approval card wording mirrored from Grok Bot desktop matches the desktop strings verbatim for each locale.
- Only `en` and the active locale catalog are loaded at runtime; `grokbot config --json` reports the active locale and source under `"language"`.
- `--json` field names and machine tokens never change across locales, while human-readable summary fields such as `pending --json`'s `.cards[].detail` and error strings use the active display language.

## Proxy and Configuration

`grokbot config init` creates `~/.grokbot/config.toml` with comments in the active display language (see [config.example.toml](config.example.toml) and [config.example.zh-CN.toml](config.example.zh-CN.toml)). Config files are searched in order: `--config` -> `GROKBOT_CONFIG` -> `~/.grokbot/config.toml` -> `grokbot.toml` beside the executable. Unknown TOML keys fail validation immediately.

`[proxy]` supports `auto` (default), `fixed`, `system`, `env`, and `direct`, with optional per-target overrides via `proxy.backend` (`api2.cursor.sh`) and `proxy.gateway` (sandbox gateway returned by `EnsureSandBox`). Default `auto` mode checks `proxy.url`, then `HTTP(S)_PROXY` / `ALL_PROXY`, then the Windows system proxy, and finally probes common local proxy ports (`7890`, `7897`, `10809`, `10808`), falling back to direct connection when none is available. Use `--proxy` for per-command overrides.

## Async Wait and Interactive Cards

For long-running tasks, send asynchronously with `--json` (without `--wait`) to get `clientNonce`, then run `grokbot wait --nonce <clientNonce>` later or in the background:

```powershell
grokbot send --agent TmpCheck --attach .\src.tar.gz --json "Run tests and write the report to /tmp/check/report.json"
grokbot wait --agent TmpCheck --nonce <clientNonce> --timeout 240 --json
```

`--timeout` defaults to `180` seconds and bounds total command execution time. Local timeouts or closing the local CLI process only close the event stream without interrupting the remote run; you can resume waiting with `grokbot wait --nonce <clientNonce>`. Only `grokbot stop` cancels the remote run.

When wait returns `state: "needs-you"`, inspect pending items with `grokbot pending --agent <name-or-id>`. Use `reply` for widgets and `allow` / `deny` for local-tool and auto-review cards; secrets forms, credential prompts, and meeting consent cards are handled in the Grok Bot desktop app.

## Output, Logging, and Exit Codes

Normal output and `--json` results go to `stdout`. Localized user-facing wait notices and errors go to `stderr`; diagnostic logs (`obsWarn` / `obsDebug`) also go to `stderr` in plain technical English.

- Release builds default to `warn` (printing warnings only for fallback paths, missing content, credential writeback failures, HTTP 403 upload fallback, and wait timeouts/errors).
- Pass `--debug` or `--log-level debug` for request and event stream logs. Combining with `--json`, `GROKBOT_DEBUG=json`, or `GROKBOT_LOG_FORMAT=json` writes JSONL records to `stderr`.
- Diagnostic log messages (`obsDebug`, `obsWarn`) remain in plain technical English across all locales so logs stay searchable without runtime template overhead.

Exit codes:
- `0`: Command succeeded, or wait finished with `state` `"done"` or `"needs-you"` (scripts should check `"state"` in JSON output).
- `1`: Argument/config error, auth or network failure, unhealthy `/health`, or wait finished with `state` `"timeout"` or `"error"`.
- `130`: Interrupted locally by `Ctrl-C` or `SIGTERM`.

## Companion Skills

- [skills/grokbot/SKILL.md](skills/grokbot/SKILL.md): General skill for AI assistants invoking `grokbot`, with [cli-and-rpc-reference.md](skills/grokbot/references/cli-and-rpc-reference.md) and [collaboration-and-artifact-patterns.md](skills/grokbot/references/collaboration-and-artifact-patterns.md).
- [skills/grokbot-specialize/SKILL.md](skills/grokbot-specialize/SKILL.md): Inspect a target repository and generate a repo-local `.agents/grokbot.md`.
- [.agents/skills/change-workflow/SKILL.md](.agents/skills/change-workflow/SKILL.md): End-to-end change and verification checklist for this repository.
- [.agents/skills/deslopify/SKILL.md](.agents/skills/deslopify/SKILL.md): Survey and cleanup workflow aligned with [DESIGN.md](DESIGN.md), [THREAT-MODEL.md](THREAT-MODEL.md), and [AGENTS.md](AGENTS.md).

## Requirements and Conventions

- Go `1.27.4` or later; supports Windows (DPAPI and `Local State`), macOS (`/usr/bin/security` reading `Grok Bot Safe Storage`), and Linux (`v10` `basic_text` or `v11` `secret-tool` Secret Service), run under the same OS account signed in to Grok Bot desktop.
- System proxy lookup on non-Windows platforms is currently a stub; configure proxies via `HTTP(S)_PROXY`, `ALL_PROXY`, or `config.toml`.
- Visible copy rules, testing rules, and pre-commit checks are documented in [AGENTS.md](AGENTS.md).

## License and Disclaimer

- This project is released under the [MIT License](LICENSE).
- `grokbot-cli` is an independent, unofficial CLI client and is not affiliated with, endorsed by, or sponsored by xAI, Grok Bot, or Cursor.
- `Grok Bot`, `xAI`, `Cursor`, and other product or service names referenced in this repository are trademarks of their respective owners. Approval card wording mirrored from the Grok Bot desktop app (`asar_*` entries in `internal/i18n/locales/`) is kept solely for display compatibility, remains the property of its respective owners, and is not covered by the MIT License.
- This tool relies on local Grok Bot desktop session files and internal protocols that may change without notice. It is provided as is, without warranty; users are responsible for evaluating upstream terms-of-service and compatibility risks.
