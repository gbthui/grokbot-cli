# Design Principles

This document outlines the main design trade-offs and code boundaries of `grokbot-cli`. Refer to the source code for file layout, naming, constants, and state-machine details; see [AGENTS.md](AGENTS.md) for visible copy rules, testing rules, and pre-commit checks, and [THREAT-MODEL.md](THREAT-MODEL.md) for security and trust boundaries.

## Scope

- Runs as a local CLI client for the Grok Bot desktop app by reusing its signed-in desktop session, without implementing a separate login flow, background daemon, or cloud keep-alive.
- Supports single-bot session operations and cross-bot messaging only, omitting the desktop app's retired built-in group chat and macOS-dependent external group chat integrations.
- Keeps only shared client code and general-purpose skills in this repository; personal cloud tool notes and repo-specific archive or build rules live outside the repository.

## Backend, Gateway, and Platform Isolation

- Backend Connect RPC and sandbox gateway calls use separate auth credentials and proxy configurations, never mixing tokens and allowing distinct proxy settings for backend and gateway traffic.
- Avoids waking a sleeping cloud host by default. Backend-hosted Temporal sessions read, write, stop, delete, and stream events directly through the backend, waking the cloud host only when invoking gateway endpoints or operating on sandbox sessions.
- OS-dependent calls (default data directory lookup per OS, Windows DPAPI / macOS Keychain / Linux Secret Service credential encryption and decryption, Windows registry proxy lookup, and OS UI language detection) are isolated under `internal/platform/` with `//go:build` tags so the rest of the codebase stays cross-platform buildable and testable. UI text embeds 32 locale catalogs under `internal/i18n/` using `go-i18n/v2` and `golang.org/x/text`, loading only the base `en` catalog and active locale file on demand at runtime to avoid parsing unused locales.

## Credentials and Concurrent Refresh

- Credentials read from the desktop app's encrypted store remain in process memory only; plaintext tokens are never printed, and user access tokens are never sent to the sandbox gateway.
- Token refresh handles both expiration during long waits and concurrent rotation by the desktop app: refreshes are serialized in-process to avoid duplicate requests, merged with the latest on-disk contents before writeback (preserving any `scoped:v1:` prefix and unknown fields), and committed via atomic replacement from a temporary file in the same directory.
- Rejects unencrypted plaintext credentials and incompatible key-bound formats; leaves DPoP-protected refresh tokens for the desktop app to renew rather than overwriting them from the CLI.

## Event-Stream Waiting and Timeouts

- Wait commands rely primarily on real-time event streams, opening the stream before sending messages or submitting cards so early events are not missed; state snapshots are fetched only when delivery is not immediately confirmed by the server, during stream reconnection, or to verify state before returning, avoiding fixed-interval polling.
- Distinguishes four outcomes—local timeout, local interrupt, remote error, and pending user request: local timeouts only close the event stream without cancelling the running cloud task, and idle waits never assume completion.
- The wait state machine handles real-world cloud reordering and stream drops: interim status messages before background `subagent` or sandbox execution, idle status frames arriving ahead of the final message frame, omitted proto3 zero-value fields, and dropped connections or empty `EOF` streams. When these occur, it fetches the latest state to verify progress and reconnects with exponential backoff.

## CLI Behavior and Limits

- `stdout` emits only command results or JSON, while user notices, warnings, errors, and debug logs go to `stderr`; command output and user-facing errors resolve display language via `--lang` > `GROKBOT_LANG` > `config.toml` `lang` > OS language > `"en"`, whereas low-level `warn` and `debug` diagnostic logs stay in concise technical English without passing through the localization template engine to avoid runtime overhead and keep logs searchable. Release builds default to `warn` level, logging warnings only on fallbacks, missing content, writeback failures, or wait timeouts/errors.
- Fails immediately on ambiguous flags or accidental-delete risks: unknown flags, empty positional arguments, or multiple bots with an unresolvable default session exit with an error; `delete` requires an explicit target and verifies record removal (removing both backend and gateway records for sandbox sessions); `call` blocks high-risk gateway commands and mutating backend methods by default.
- Wait commands set an overall timeout at entry and stop issuing new network requests once expired; HTTP response bodies, individual event-stream frames, and local file uploads enforce size caps.

## Code Maintenance and Simplification

- Extract shared helpers only when underlying state and invariants match, rather than wrapping code merely for surface similarity.
- When the upstream desktop app changes protocols or retires old features, remove obsolete branches and trim state fields directly instead of layering compatibility patches over legacy logic.
