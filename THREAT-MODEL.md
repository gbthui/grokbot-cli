# Threat Model

This document describes the security controls and trust boundaries of `grokbot-cli`, covering local credential handling, backend and gateway isolation, `call` restrictions, and operator precautions.

## System and Trust Boundaries

`grokbot-cli` runs locally as a single-shot process under the signed-in OS user's permissions, with no background daemon and no listening ports. It reads `sand-secrets.json`, desktop state files, and (on Windows) `Local State` from the OS-specific Grok Bot data directory (Windows `%APPDATA%\Grok Bot`, macOS `~/Library/Application Support/Grok Bot`, Linux `$XDG_CONFIG_HOME/Grok Bot` or `~/.config/Grok Bot`), and makes outbound connections to backend Connect RPC (`api2.cursor.sh`), object storage (S3 presigned URLs), and the sandbox gateway returned by `EnsureSandBox`.

Sensitive data and capabilities in scope include the AES-256 key decrypted via Windows DPAPI, Safe Storage passwords from macOS Keychain or Linux Secret Service, account access and refresh tokens, sandbox gateway tokens, proxy passwords in config or environment variables, and local command execution approved via `allow`.

Other local programs running under the same OS user account can already read the Grok Bot data directory and access the current user's DPAPI, Keychain, or Secret Service (Linux `v10` `basic_text` mode uses Chromium's fixed passphrase `peanuts`). Processes under the same local OS account are outside `grokbot-cli`'s isolation boundary.

## Client Security Controls

### Credential Protection and Isolation

- Credentials are decrypted only in process memory; normal subcommand `stdout`, `stderr`, and `--json` outputs never print access tokens, refresh tokens, AES keys, or gateway tokens. Only when `grokbot call` is invoked explicitly with `--unsafe` to debug raw endpoints does the CLI print the raw server or gateway JSON response directly to `stdout` (for example, `EnsureSandBox` responses include a gateway token).
- User access tokens are sent only to the backend endpoint, never to the sandbox gateway; gateway requests carry only the gateway token returned by `EnsureSandBox`, and `/health` requests carry no `Authorization` header.
- When reading `sand-secrets.json`, the CLI rejects unknown storage versions (only omitted or `version: 1` is accepted), `plaintext:v1:` plaintext credentials, and `\x00sand-local-exec-file-key:v1\x00` key-bound format. When `cursor-accounts` is present, it reads only the explicitly selected active account without falling back to guess other accounts. When encountering a `dpop:v1:` refresh token, it skips plaintext refresh to avoid breaking the desktop session.
- When writing refreshed tokens back to disk, the CLI re-reads and validates the latest file contents before every write and rename retry, updates only the record for the active session's account, writes a `0600` temporary file in the same directory, and replaces the original file atomically. If reading shows the file was deleted, upgraded to an unsupported version, or stripped of that account, writeback is skipped (no file lock is shared with the desktop app across processes, so re-reading and merging on each retry keeps the race window small).
- `config` output redacts usernames and passwords in proxy URLs; logs and error messages strip credentials, query strings, and fragments from URLs to avoid leaking proxy passwords or S3 presigned parameters.

### Accidental Deletion Guards and Raw RPC Restrictions

- `delete` requires an explicit target bot and does not omit the argument to delete the currently selected session by default.
- When an account has multiple bots and none matches the session last selected in the desktop app, omitting `--agent` exits with an error rather than defaulting to the first list entry.
- Under gateway mode, `grokbot call` blocks high-risk commands by default (such as resetting the host, clearing storage, changing external channels, or writing secrets). Under backend mode, it requires `--body` to be a JSON object, allows only read-only query methods by default, and rejects all `Admin*` and `*Internal` methods as well as methods returning plaintext secrets (such as `ListGrokBotUserFormVaultEntries` and `ListSandSetupManifests`). Restricted operations require passing `--unsafe`.

### Argument Validation and Size Limits

- Flag parsing fails immediately on unknown flags, missing flag values, or empty positional arguments (such as `--agent=""`), preventing misspelled flags from turning following message text into flag values.
- Network reads and local uploads enforce size caps: `64 MiB` for HTTP response bodies, `32 MiB` for Connect stream frames and after gzip decompression, `32 MiB` for a single gateway SSE event, and `256 MiB` for a single local attachment.

## Operator Precautions

### Local Command Approval and `--unsafe`

Cloud bot requests to execute commands on the local machine are governed by `localToolPermission` in `~/.grokbot/settings.json`; running `grokbot allow` submits approval to the server and triggers local execution. Inspect commands with `grokbot pending` before approving, and use `--always` (which permanently allows matching rules) and `--unsafe` (which skips local `call` checks) cautiously. In shared terminals or logged environments, avoid printing raw `grokbot call --unsafe` responses that may contain gateway tokens.

### Shared Cloud Disk and Uploaded Files

All bots under the same account share one cloud host's disk (`/workspace`, `/home/box`, `/tmp`) and desktop Chrome login sessions. `grokbot delete` removes only that bot's conversation history, memory, and configured Routines (Temporal sessions remove only the backend record without waking or contacting the sandbox gateway); files it wrote on the cloud disk remain.

Before uploading files or code archives with `--attach`, exclude private keys, environment configs, scripts with passwords, and unredacted data samples. Enter passwords, API keys, and verification codes through the Grok Bot desktop app's Vault or secure forms rather than pasting them into regular messages.

### Proxies and Upstream Protocol

When a proxy server is configured, request traffic routes through it, so proxy trustworthiness depends on your environment. In default `auto` mode, when `proxy.url` and proxy environment variables are unset and the system proxy is disabled, the CLI runs short-timeout TCP probes in parallel against common local loopback proxy ports (`127.0.0.1:7890`, `7897`, `10809`, `10808`) and picks the first listening port in order (skipping probing if `no_proxy` / `NO_PROXY` matches); set `proxy.mode` to `direct`, `env`, or `system` to disable auto-discovery. The backend and gateway endpoints called by the CLI come from Grok Bot desktop's internal protocol; upstream server permission policies and API changes are outside this repository's control.

## Issue Ownership Reference

| Symptom | Ownership |
| --- | --- |
| `--debug` logs, `config` output, or error messages expose access tokens, proxy passwords, or S3 presigned parameters. | Client security bug; fix redaction logic. |
| User access tokens are sent to the sandbox gateway or third-party presigned URLs. | Client credential isolation bug; fix immediately. |
| Without `--unsafe`, `grokbot call --backend` allows `Admin*`, `*Internal`, plaintext-secret methods, or mutating methods. | Client allowlist gap; fix permission checks. |
| Overlong gateway SSE lines or oversized gzip frames cause unbounded memory growth. | Client failed to enforce size caps; check limits. |
| Another program under the same OS account reads `sand-secrets.json`. | Within OS same-account permissions; outside CLI isolation. |
| `--attach` uploaded a private key, or `allow --always` approved a dangerous local command. | Operator action; outside client enforcement. |
| Desktop update changed API fields or retired an old feature, causing CLI errors. | Upstream protocol change compatibility issue, not a security vulnerability. |
