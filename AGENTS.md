# AGENTS.md

See [DESIGN.md](DESIGN.md) for design principles and [THREAT-MODEL.md](THREAT-MODEL.md) for security and trust boundaries. Follow [change-workflow](.agents/skills/change-workflow/SKILL.md) when modifying code or documentation in this repository, use [deslopify](.agents/skills/deslopify/SKILL.md) for simplification surveys or patch cleanup, and use [grokbot-specialize](skills/grokbot-specialize/SKILL.md) when generating `.agents/grokbot.md` for other repositories.

## Visible Copy Guidelines

These rules apply to all user-facing text and accompanying documentation, including all 32 locales in `internal/i18n/locales/active.*.toml` (help text, stdout messages, errors, pending card titles, and user notices), `template_config`, example configs (`config.example*.toml`), README files (`README.md` and `docs/i18n/README.*.md`), repository documentation, and companion skills.

### Canonical Sources and Translation Scope

- Treat `README.md` and `internal/i18n/locales/active.en.toml` as the canonical sources (with `docs/i18n/README.zh-CN.md` and `internal/i18n/locales/active.zh-CN.toml` as Simplified Chinese references).
- Do not read `docs/i18n/README.*.md`, `docs/i18n/INDEX.md`, or non-English `internal/i18n/locales/active.*.toml` files during routine codebase exploration, debugging, code review, or text search; exclude translated directories when searching (for example, `git grep <pattern> -- . ':!docs/i18n' ':!internal/i18n/locales'`, and search `internal/i18n/locales/active.en.toml` directly when looking up localized strings).
- Read or edit translated files only when syncing user-facing copy or `README.md` changes across locales, or when investigating a locale-specific issue. Rely on `go test ./internal/i18n` (`TestCatalogIntegrity`) rather than manual reading to verify locale TOML parsing, key alignment, template variables, and plural rendering across all 32 locales.

### Writing Style

- Avoid GPT-style phrasing: do not use inflated adjectives, marketing buzzwords, filler openers, formulaic contrast transitions, empty summary clauses, or excessive bold lead-ins.
- Use everyday technical terms: write directly and accurately using standard engineering vocabulary, without bureaucratic wording or literal translations of internal code identifiers.
- Avoid colloquial or chatty phrasing: keep the tone neutral, direct, and matter-of-fact rather than conversational.
- Name the exact target in errors and notices: use `backend` or `server` for Connect RPC calls, and `gateway` or `host` for sandbox calls. Do not mix them.
- Wrap argument placeholders in help text with angle brackets and preserve conventional acronym casing (e.g., `<name>`, `<name-or-id>`, `<entry-id>`, `<JSON>`).
- Keep `template_config` in `internal/i18n/locales/active.*.toml` and all `config.example*.toml` files in sync whenever default config fields or comments change.
- Avoid duplicating the same rules, checklists, or technical details across repository documents and `.agents/skills/`: keep each piece of guidance in its primary document and link to it from elsewhere instead of repeating it. Standalone skills under `skills/` (unlike repo-internal `.agents/skills/`) must remain self-contained and must not link to or reference other files in this repository outside their own skill directory (such as `README.md`, `DESIGN.md`, `THREAT-MODEL.md`, or `AGENTS.md`); within a skill directory, link to its own `references/` instead of repeating details across `SKILL.md` and `references/`.
- Keep diagnostic logs (`obsDebug`, `obsDebugErr`, `obsWarn`) in concise technical English instead of routing them through `internal/i18n`, avoiding hot-path formatting overhead and keeping structured logs searchable; localize user-facing output and errors through `internal/i18n`.
- Do not change `--json` output field names, English proxy source labels asserted by tests (`proxy.backend (direct)`, `no_proxy`, `windows-system`, `local-auto`), or language source labels (`--lang`, `env:GROKBOT_LANG`, `config.lang`, `os`, `default`).
- Do not rewrite `asar_*` entries in `internal/i18n/locales/active.*.toml` (used by `formatMCPApprovalSummary`, `formatApprovalSummaryCopy`, `formatAwaitingReason`, `pendingCards`, and `cardTitle` in `agents.go`) for stylistic preference; these strings match the official Grok Bot desktop language pack and should only be updated when upstream desktop copy changes.

## Testing Guidelines

- Test externally observable behavior from `run()` or real HTTP / event-stream entry points, covering exit codes, `stdout`/`stderr` separation, JSON output, `sand-secrets.json` writebacks, request header isolation, whether the cloud host is woken, and verifying that error exits neither modify local files nor send blocked requests. Call internal package functions directly only for low-level logic that is hard to isolate at the command boundary (such as AES-256-GCM encoding/decoding, numeric boundary conversions, response body / SSE / Connect frame size limits, and proxy bypass rules).
- Do not couple tests to internal implementation details: do not construct or assert private state such as `turnWatchState` or `watchCursor`, do not test internal caches, lazy initialization state, slice capacities, optimization branches (such as `isEntriesSortedBySeq`), or allocation counts (`testing.AllocsPerRun`), and do not keep test-only wrapper functions in production code. Changing internal data structures or optimizing performance while preserving external behavior must not break existing tests. Validate pure performance optimizations with existing tests without keeping internal unit tests or new test functions in the repository (when profiling or optimizing, use a temporary benchmark or request-count PoC to compare before and after, then delete the temporary file; only fold assertions into existing tests when covering a previously untested input case such as out-of-order or duplicate messages).
- Split tests by module into the corresponding `*_test.go` file (config and proxy, session and security boundaries, command dispatch, event stream) instead of mixing unrelated topics in one file. Share credential store mocks, test configs, and frame-encoding helpers in `helpers_test.go` rather than repeating `httptest` setup. Before adding new cases, check existing tests on the same topic and fold similar inputs into existing tests or table-driven cases instead of adding near-duplicate test functions.
- Keep tests deterministic and independent of the host OS UI language: use channels to control server frame order in event-stream tests instead of `time.Sleep` synchronization, and avoid overly tight timeout limits. Assert every counter and channel declared in mocks, or remove unused ones. When asserting locale-specific help text, error messages, or card copy, pass `--lang` explicitly in CLI tests (or call `i18n.Configure` and restore with `t.Cleanup(i18n.ResetDefault)` in package tests) so tests pass under `en`, `zh-CN`, and `LC_ALL=C`.
- Do not add `t.Parallel()` to tests that mutate package-level globals (such as `openSecretStoreFn`, `buildMode`, or `setObsTestWriter`), and restore original values in `t.Cleanup`.
- Test only external behavior contracts: do not write tests that merely restate constants or simple formulas; in error assertions, check exit codes, error types, or fixed identifiers (such as flag names, server error codes, or desktop-synced copy) rather than matching ordinary error wording; in log tests, verify secret redaction and valid JSONL formatting rather than layout details.

## Pre-Commit Checks

Run the following Go compiler syntax and static checks from the repository root before every `git commit`, and resolve any failures before committing:

```powershell
go build ./...
go vet ./...
go fix -diff ./...
go test ./...
```

- `go build ./...`: checks Go syntax and types across all packages. If changes touch `internal/platform/` or platform build tags (`//go:build`), also run a non-Windows cross-compilation check (e.g. `$env:GOOS='linux'; $env:GOARCH='amd64'; go build ./...; go vet ./...; Remove-Item Env:GOOS, Env:GOARCH`).
- `go vet ./...`: runs the standard Go static analyzer for format strings, unreachable code, build tags, and common defects.
- `go fix -diff ./...`: checks code against modern Go syntax and standard library usage for the current `go.mod` version (run `go fix ./...` if fixes are suggested).
- `go test ./...`: compiles test files and verifies all unit tests pass.
- All modified `.go` files must pass `gofmt -l` with no unformatted files remaining.
- Review staged changes and commit messages to ensure no personal or sensitive data is committed: never commit real credentials, tokens, API keys, proxy passwords, OS usernames, machine-specific absolute paths (such as `C:\Users\<user>\...`, `/Users/<user>/...`, or `/home/<user>/...`), personal account IDs, email addresses, private/internal hosts, or unredacted response dumps. Use generic placeholders or repository-relative paths in examples, docs, and tests.
