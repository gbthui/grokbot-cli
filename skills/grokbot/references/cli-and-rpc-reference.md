# CLI Subcommands and RPC Reference

## Common Subcommands

### Account, Config, and Cloud Host Checks

```bash
grokbot whoami --json                 # Show signed-in account, team, and token expiration (does not wake the cloud host)
grokbot config [init [--force] | path] # Show config path, data dir, and effective proxy settings, or initialize config.toml
grokbot agents [--json]               # List all available single bots under the current account
grokbot box                           # Wake the default cloud host and show gateway URL and status
grokbot health                        # Check gateway /health (wakes the cloud host)
```

### Creating and Deleting Bots

```bash
grokbot create <name> [description]   # Create a Temporal or sandbox bot automatically from account capabilities
grokbot delete --agent <name-or-id>   # Target required; Temporal sessions delete the backend record, sandbox sessions delete both backend and gateway records
```

### Messaging, Waiting, Stopping, and Pending Cards

```bash
grokbot send [--agent <name-or-id>] [--from <sender-bot> --to <recipient-bot>] [--attach <file-path>]... [--reply-to <entry-id> [--quote <quote>]] [--wait] [--timeout <seconds>] [<message>]
grokbot agent-send --from <sender-bot> --to <recipient-bot> [--reply-to <entry-id>] [--wait] [--timeout <seconds>] <message>
grokbot wait [--agent <name-or-id>] [--nonce <clientNonce>] [--timeout <seconds>]
grokbot tail [--agent <name-or-id>] [--limit <count>]
grokbot stop [--agent <name-or-id>]
grokbot pending [--agent <name-or-id>]
grokbot reply [--agent <name-or-id>] [--entry <entry-id>] [--wait] [--timeout <seconds>] <option-or-text>
grokbot allow [--agent <name-or-id>] [--entry <entry-id>] [--always] [--wait] [--timeout <seconds>]
grokbot deny [--agent <name-or-id>] [--entry <entry-id>] [--wait] [--timeout <seconds>]
```

All commands accept the global flags `--json`, `--lang <locale|auto>`, `--debug`, `--log-level <silent|warn|debug>`, `--proxy <proxy|direct|system|env|auto>`, and `--config <path>` (unknown flags return an error immediately instead of parsing following message text as flag values; separate messages starting with `-` using `--`). Display language resolves in order: `--lang` -> `GROKBOT_LANG` -> `config.toml` `lang` -> OS UI language -> `"en"` (`"auto"` skips explicit settings and detects the OS language; 32 locales are supported and shown under `language` in `grokbot config --json`). JSON field names and state enums stay fixed across locales, while human-readable strings such as `cards[].detail` in `pending --json` and error messages follow the active display language. Default `release` builds use `warn` level, writing warnings to `stderr` only on fallback paths, missing content, credential writeback failures, HTTP 403 chunked upload fallback, and wait timeouts/errors; passing `--debug` (or setting `GROKBOT_DEBUG=1`, `GROKBOT_LOG_LEVEL=debug`, or `log_level = "debug"` in `config.toml`) writes English request and event-stream logs to `stderr` (with `--json`, `GROKBOT_DEBUG=json`, or `GROKBOT_LOG_FORMAT=json`, logs emit as JSONL without mixing into `stdout` JSON; effective level and source appear under `observability` in `grokbot config --json`). `--agent` accepts `-a` as shorthand; omitting `--agent` when the account has multiple bots and none matches the desktop app's last selected session returns an error instead of picking the first list entry. `--timeout` defaults to `180` seconds; wait exits `0` when `state` is `done` or `needs-you`, `1` when `state` is `timeout` or `error` (remote turn failure; `health` also exits `1` when the gateway is unhealthy), and `130` on local `Ctrl-C`. `--quote` requires `--reply-to`; `send --from` and `agent-send` do not support `--attach` or `--quote` (`256 MiB` limit per local attachment); `pending --json` includes both display text `options` and submitted values `optionValues` in `cards`.

## Raw Gateway and Backend RPC (`grokbot call`)

### Gateway RPC (without `--backend`; wakes the default cloud host)

Common read-only commands: `listAgents`, `getHostStatus`, `readAttachmentText` (`{"path":"..."}`), `readAttachmentChunk` (`{"path":"...","offset":0,"length":32768}`), `readAttachmentImage`.

High-risk commands requiring `--unsafe`: `resetForeverBox`, `clearBoxStoreNow`, `deleteAgent`, `deleteAgents`, `updateHostNow`, `updateForeverBox`, `setHostSettings`, `connectChannel`, `disconnectChannel`, `refreshChannel`, `submitSecret`, `storeSecret`, `setBoxSecrets`, `carryBoxSecretsToBot`, `revealBoxCardSecrets`, `getCloudAgentAppSecrets`, `getAutomationWebhookCredential`, `requestWebAuthnCeremony`.

### Backend `GrokBotService` RPC (`grokbot call --backend`; does not wake the cloud host)

`--body` must be a JSON object. By default the CLI allows only read-only methods: methods starting with `Get`, `List`, `Read`, `Search`, `Browse`, or `Has` (excluding all `Admin*` and `*Internal` methods as well as `ListGrokBotUserFormVaultEntries` and `ListSandSetupManifests`, which return plaintext secrets), plus `ResolveGrokBotAttachmentReads` and `ResolveGrokBotAgentFileReads`.

All `Admin*` and `*Internal` methods, the sensitive read methods above, and mutating methods (such as `StartFreshGrokBotConversation`, `RollBackGrokBotConversation`, `RecreateSandBox`) are blocked locally unless `--unsafe` is passed. When calling raw commands with `--unsafe` (such as `EnsureSandBox` or `ListGrokBotUserFormVaultEntries`), `stdout` prints the raw server or gateway JSON response (which may include gateway tokens or plaintext secrets)—do not print it in shared or logged terminals.

Common read-only query examples:

```bash
# Inspect enabled backend capabilities on the current account (such as temporalCreationEnabled, agentMessagingEnabled)
grokbot call --backend GetGrokBotRuntimeCapabilities

# Search conversation transcripts by keyword
grokbot call --backend SearchGrokBotTranscripts --body '{"query":"keyword"}'

# List reference files attached to a bot (excludes /tmp temporary files)
grokbot call --backend ListGrokBotAgentFiles --body '{"agentId":"<botUUID>"}'
```

## Proxy Configuration and Auth Troubleshooting

`~/.grokbot/config.toml` defaults to `[proxy].mode = "auto"`, checking `proxy.url`, environment variables `HTTP(S)_PROXY`/`ALL_PROXY`, the Windows system proxy, and common local proxy ports (`7890`, `7897`, `10809`, `10808`), falling back to direct connections when none match. `[proxy].backend` and `[proxy].gateway` can specify separate proxies for backend and gateway traffic. `NO_PROXY` and the Windows bypass list support wildcards, domain suffixes (including trailing-dot FQDNs), CIDRs, and IPv6 addresses with Zone IDs (such as `fe80::1%eth0`), without IDNA / Punycode conversion; WinINet `socks=host:port` and `socks=socks://host:port` entries both normalize to `socks5://`.

If gateway connections fail with `ECONNREFUSED` or `417`, run `grokbot config` first to inspect the active proxy configuration for backend and gateway, then retry with `--proxy http://127.0.0.1:10808`. Credentials are read only from `sand-secrets.json` in the local Grok Bot data directory and plaintext tokens are never printed (`config --json` also redacts passwords in proxy URLs). The CLI refreshes tokens automatically within `5` minutes of expiration while preserving the original `scoped:v1:` prefix on writeback, and refreshes and retries once if a long wait hits HTTP `401`. If token refresh returns `shouldLogout`, ask the user to sign in again in the desktop app.
