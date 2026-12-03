---
name: change-workflow
description: End-to-end change workflow for modifying grokbot-cli, covering upstream desktop verification, repo design/security/style/testing rules, local Go and performance PoC checks, cloud grokbot race/review/live verification, build/install hygiene, and docs/skill sync. Use when implementing features, fixing bugs, syncing upstream Grok Bot desktop changes, or making non-trivial edits in grokbot-cli.
---

# Change Workflow

Steps and checkpoints for modifying `grokbot-cli`. Follow the linked documents directly for detailed rules rather than duplicating them here.

## 1. Verify Upstream Behavior and History Before Editing

- Read [DESIGN.md](../../../DESIGN.md), [THREAT-MODEL.md](../../../THREAT-MODEL.md), and [AGENTS.md](../../../AGENTS.md).
- For changes touching upstream protocol, client version, feature flags, or desktop card copy, check actual behavior and copy in the locally installed Grok Bot desktop app first, using read-only backend RPCs when needed (see [cli-and-rpc-reference.md](../../../skills/grokbot/references/cli-and-rpc-reference.md)).
- Make edits strictly based on verified facts and within task scope; avoid adding unsupported compatibility or fallback branches.
- Before removing or rewriting an existing compatibility, retry, state verification, or security check branch, check its introducing commit and corresponding tests with `git log -S` or `git blame`.

## 2. Implementation, Testing, and Local Checks

- Follow [DESIGN.md](../../../DESIGN.md) and [THREAT-MODEL.md](../../../THREAT-MODEL.md) for code structure and security boundaries.
- Follow "Visible Copy Guidelines" (and [docs/writing-style.zh-CN.md](../../../docs/writing-style.zh-CN.md) for Simplified Chinese) and "Testing Guidelines" in [AGENTS.md](../../../AGENTS.md). After modifying production `.go` code, write `go test -coverprofile` output to a temporary path outside the repository, inspect `git diff` to verify new or changed branches are covered, and fold any missing branch coverage into existing tests.
- When changing backend or gateway request flows, stream reconnection, backoff delays, or large-input tests, check request counts, reconnection latency, and large allocations so fixes do not degrade performance. When optimizing performance or fixing performance issues, write a temporary PoC first (such as counting mock requests, `runtime.ReadMemStats`, or `go test -bench -benchmem`) to compare before and after on identical inputs; after confirming improvement, update production code and delete the temporary PoC file. Fold externally observable request-count bounds or recovery edge cases into existing entry-point tests.
- Run all commands listed under "Pre-Commit Checks" in [AGENTS.md](../../../AGENTS.md) (including non-Windows cross-compilation when needed). When changes touch logging, build modes, or branches that fall back, reconnect, skip state sync, or ignore non-fatal errors, check `obsWarn` / `obsDebug` / `obsDebugErr`, `TurnWatchStats` counters, and URL redaction, and verify `--debug` output against [README.md](../../../README.md).

## 3. Cloud Data Race, Independent Review, and Live Testing

Use temporary bots as described in [skills/grokbot/SKILL.md](../../../skills/grokbot/SKILL.md) and [collaboration-and-artifact-patterns.md](../../../skills/grokbot/references/collaboration-and-artifact-patterns.md):

- For changes touching concurrent state machines, stream reconnection, lock scopes, token refresh, or multiple files, run `go test -race ./...` in the cloud Linux environment and run an independent code review in a separate temporary bot.
- For changes touching real protocol interactions, session management, attachment uploads, wait logic, or interactive cards, test the newly built binary live against a temporary bot.

## 4. Build, Install, and Documentation Sync

- After modifying Go source, build into `bin/` and install the updated binary per [README.md](../../../README.md); do not leave build artifacts or temporary archives in the repository root.
- Sync affected documentation across [README.md](../../../README.md), [DESIGN.md](../../../DESIGN.md), [THREAT-MODEL.md](../../../THREAT-MODEL.md), [AGENTS.md](../../../AGENTS.md), [docs/writing-style.zh-CN.md](../../../docs/writing-style.zh-CN.md), [deslopify](../deslopify/SKILL.md), and [skills/grokbot/SKILL.md](../../../skills/grokbot/SKILL.md) (including its `references/`). Only sync localized READMEs under `docs/i18n/README.*.md` (and [docs/i18n/INDEX.md](../../../docs/i18n/INDEX.md) when the language list changes) when user-facing `README.md` content changes; when updating many locales, handle translation sync as a separate final step or in isolated subagent batches instead of loading all translated files into the main context. After editing skills, check frontmatter, relative links, and line endings.

## 5. Commit and Periodic Cleanup

- Run `git status --short` and `git diff --check` before committing, and review `git diff` against the Visible Copy Guidelines and Pre-Commit Checks in [AGENTS.md](../../../AGENTS.md). Split unrelated changes into separate commits.
- Run [deslopify](../deslopify/SKILL.md) periodically after multiple rounds of edits.

## Check Scope by Change Type

| Change Type | Check Upstream Desktop | `-coverprofile` | Cross-Compile | Cloud `-race` & Review | Live Cloud Test | Build & Install |
| --- | --- | --- | --- | --- | --- | --- |
| Docs / skills / copy only | Only for desktop-synced copy | No | No | No | No | No |
| Internal refactor / perf / test cleanup | `git blame` before removing branches | When editing production code | When editing platform layer | When changing concurrency, multiple files, or skipping requests/state sync | No | When editing production code |
| Flags / config / proxy / logging | No | Yes | When editing platform layer | When changing concurrency or multiple files | Local command test | Yes |
| Protocol / stream / refresh / attachments / cards | Required | Yes | When editing platform layer | Yes | Required | Yes |
