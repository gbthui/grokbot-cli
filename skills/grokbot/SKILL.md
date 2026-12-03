---
name: grokbot
description: Delegate tasks asynchronously to Grok Bot's isolated cloud agent runtime (persistent Linux computer, Chrome GUI, native full-archive X and web search, and scheduled/webhook routines) via grokbot CLI without occupying the local workspace or blocking ongoing work. Start independent background tasks early and collect results later when local work benefits from an unprimed second-model review, live X or external documentation research, clean overseas network/TLS comparison checks, isolated Linux test or document/media runs, persistent /workspace projects, or multi-bot verification.
---

# grokbot

`grokbot` reuses the local Grok Bot desktop login session (read from `sand-secrets.json` in the OS user data directory, decrypted via DPAPI on Windows, Keychain on macOS, or `v10` `basic_text` / `v11` Secret Service on Linux; usable only on a machine signed in to the desktop app). It sends messages to cloud Grok Bots, uploads files, waits asynchronously for results, sends cross-bot messages, and reads files from the cloud host. It connects to the Grok Bot desktop app backed by a persistent cloud computer, not the local terminal coding CLI `grok` (Grok Build) or raw model APIs.

Cloud tasks run on a separate remote Linux host without occupying the local workspace, processes, or terminal sessions, and are unaffected by later local edits, branch switches, or local builds. Whenever a task can run alongside current work, send it asynchronously via `grokbot send --json` without `--wait` (or move `grokbot wait` to the background right after sending), continue local work, and fetch results later by `clientNonce` instead of blocking.

## Cloud Environment and Persistence

All cloud bots under the same account share one US-hosted Debian 13 cloud computer (observed 8 vCPU, 16 GiB RAM, user `box`, default working directory `/workspace`). The cloud environment includes a full agent runtime that runs background `subagent` tasks, fetches web pages directly, searches public historical X posts without a personal X login, and controls a desktop Chrome instance with saved login sessions (`/home/box/chrome-profile`). Each bot has its own desktop display (one UI action at a time per screen), but filesystem paths, browser cookies, and CLI credentials are shared across all bots on the same account—screens do not isolate data. Enter passwords or secrets through desktop secure forms or the Vault instead of writing them into messages or memory.

Preinstalled and missing tools:
- **Preinstalled**: Go, Python 3 (`uv`, `pandas`, `numpy`, `openpyxl`, `python-docx`, `python-pptx`, `Pillow`, `bs4`, `lxml`, `defusedxml`), Node (`npm`/`pnpm`/`bun`), Rust, `git`/`gh`, `curl`/`wget`, `jq`, `ripgrep`, Chrome, FFmpeg, LibreOffice, `poppler-utils` (`pdftotext`/`pdftoppm`), `psql`, `gcc`, and Noto CJK fonts. Do not script Playwright or CDP to take over the signed-in desktop Chrome; instruct the bot to operate the browser directly when page inspection or screenshots are needed.
- **Not installed**: `docker`, `g++`/`make`/`cmake`, `pandoc`, `xmllint`, `7z`, and `zip` (only `unzip` and `tar` are installed; package archives as `tar.gz`). System packages installed manually do not survive cloud image updates or resets.
- **Extra tools directory (`/workspace/toolchains`)**: Cloud command execution starts with a minimal default `PATH` and does not source `.bashrc`. When additional runtimes or CLI tools are installed under `/workspace/toolchains/`, run `. /workspace/toolchains/env.sh` first to load environment variables (check project `.agents/grokbot.md` or cloud `/workspace/toolchains/README.md` for installed tools). Avoid the cleaned directory names listed below when installing tools.

Directory retention rules:
- `/workspace` and `/home/box` live on a separate persistent disk (~125 GiB) and survive host sleep and routine updates. However, `/tmp`, `node_modules`, Python `venv`, and directories under `/workspace` named `dist`, `build`, `out`, `coverage`, `target`, dot-prefixed cache directories (such as `.cache`, `.next`), `browser-cdp`, and `screenshots` may be removed when the cloud instance is replaced.
- Keep code, docs, and data needed later under ordinary directory names in `/workspace/<project>/`, and fetch important results back locally or commit them to Git. Place single-task temporary files under `/tmp/<task>/<bot>/`.

Network egress and local execution permissions:
- The cloud host cannot read unuploaded local files; pass `--attach <file-path>` when inspecting local code or samples.
- Cloud commands and web fetches use US egress by default (even when "route through this computer" is enabled in the desktop app, only browser traffic routes locally, not CLI egress). If a site (such as `crates.io`) blocks cloud egress or displays a CAPTCHA or login prompt, ask the user to handle it in the desktop app rather than trying to bypass it.
- Commands requested to run on the local machine are controlled by `localToolPermission` (default `ask`) and auto-review rules in `~/.grokbot/settings.json`; matching requests pause and wait for approval.

## Suitable Use Cases

Because cloud tasks do not occupy the local environment, run them concurrently with local work (for example, external research, independent code review, isolated Linux tests, or document conversion in the background while continuing local edits) rather than waiting serially until all local edits finish.

Except when running fixed test commands, specify the goal, constraints, and output file paths; the cloud runtime invokes built-in search, scripts, and background `subagent` workers on its own without step-by-step shell commands:

- **Independent code review and verification (unprimed)**: When debugging hard issues, reviewing architecture, or running black-box verification, provide only source code (or requirements), input/output samples, and observed symptoms—omit local hypotheses or proposed fixes so the reviewer stays unbiased.
- **Live external docs and historical X search**: The cloud host includes unauthenticated full-archive X search (returning original `x.com` URLs) and direct overseas web fetching. Ask it to search and include source URLs when checking recent tool changes, undocumented compatibility issues, security advisories, or maintainer discussions on X / GitHub.
- **Overseas network and API checks**: When local requests pass through a system proxy, tunnel, or split-routing rules and hit unexpected redirects, TLS handshake errors, or suspected egress blocks, have the cloud host request the public URL directly from US egress and compare status codes, response headers, and certificate chains to separate server faults from local proxy issues.
- **Isolated Linux tests and document/media processing**: Suitable for tests awkward to run on local Windows (such as CGO-dependent `go test -race`, Linux signal handling, and shell script compatibility), running external projects or `fuzz` tests in isolation, or format conversion and layout checks using preinstalled LibreOffice, `pdftotext`, FFmpeg, and Python document libraries.
- **Ongoing projects, signed-in web checks, and offline scheduled tasks**: Keep multi-turn project files under `/workspace/<project>/`; inspect internal web pages lacking open APIs via the signed-in desktop Chrome with screenshots; for tasks triggered on a schedule or via webhook while the local computer is offline, create a long-lived bot with a configured Routine (see [collaboration-and-artifact-patterns.md](references/collaboration-and-artifact-patterns.md)).

## Project Configuration (.agents/grokbot.md)

Before dispatching tasks, check whether `<workspace>/.agents/grokbot.md` exists; if the workspace contains multiple independent sub-repositories, also check `<subproject>/.agents/grokbot.md`. This file is read locally when invoking `grokbot` and documents project-specific use cases, cloud environment load commands, build caveats, archive exclusions, and redaction rules. Keep project-private paths, internal URLs, and business rules in the local `.agents/grokbot.md` rather than writing them into the shared `grokbot` skill.

## Session Management

Run `grokbot agents` before sending messages to inspect existing sessions. When an account has multiple bots and the target differs from the session last selected in the desktop app, omitting `--agent` returns an error; pass `--agent <name-or-id>` explicitly in commands and scripts. Unless explicitly asked by the user, do not send test messages to the user's daily primary session, and do not modify or delete it.

Choose between temporary and long-lived bots by task scope:
- **One-off tasks (create a `Tmp*` temporary bot and delete it afterward)**: For single-run tests, code reviews, network comparisons, or research, create a temporary bot prefixed with `Tmp` (`grokbot create Tmp<name> "<role>"`) and write intermediate files under `/tmp/<task>/<bot>/` (use per-bot subdirectories when running bots in parallel to avoid filename collisions; use a shared directory when sequential steps exchange files). After retrieving results, run `grokbot delete --agent` and re-run `grokbot agents` to confirm removal. Remove any temporary directories created under `/workspace` manually, as deleting a bot does not delete disk files.
- **Ongoing projects or scheduled tasks (create a long-lived bot)**: When retaining conversation memory, continuing work on a project, or running scheduled / webhook Routines while the local computer is offline, confirm the bot name and role with the user before creating it, and keep the session after each turn rather than deleting it. Running `grokbot delete` permanently deletes that bot's conversation history, memory, attachments, and all configured Routines; to remove it from the desktop sidebar without stopping Routines, hide the session in the desktop app instead. Saving cloud Skills or configuring Routines requires messaging that bot's main session directly—background `subagent` workers cannot change those settings.

## Common Patterns

### Async Send and Nonce Wait

Cloud tasks do not occupy the local environment, so local file edits, branch switches, and other commands can continue concurrently. Except when the next step needs the reply immediately (such as answering an interactive card), send asynchronously by default instead of blocking with `--wait`:

```bash
grokbot send --agent TmpFuzzer --attach path/to/file.go "Task description" --json
```

Sending immediately returns `clientNonce` in JSON; wait for results in either of two ways:

- **Wait later by `--nonce`**: Note `clientNonce`, continue local work, and run `grokbot wait` when ready for results (meanwhile inspect `isRunning` via `grokbot agents --json` or check whether output files exist via `readAttachmentText`).
- **Run `grokbot wait` in the background**: When the terminal or tool environment supports background commands, move `grokbot wait` to the background right after sending, continue local work, and read results once it exits. When sending to multiple bots concurrently, start a separate background `wait` per bot rather than chaining multiple long-timeout `wait` calls in one command:

```bash
grokbot wait --agent TmpFuzzer --nonce <clientNonce> --timeout 240 --json
```

Always pass `--nonce <clientNonce>` when waiting after an async send: without `--nonce`, `grokbot wait` reads the reply to the latest user message, which can return the previous turn's reply if the new message has not landed or started running yet. While cloud background `subagent` tasks (`hasRunningSubagents`) or sandbox command handoffs (`boxHandoffRequestId`) are active, the CLI waits until the full turn finishes.

`--timeout` defaults to `180` seconds and bounds total runtime for a single command (including attachment uploads and HTTP requests): `240` to `300` seconds suits ordinary builds and tests; multi-source research or multi-`subagent` runs often take 5 to 10 minutes (commonly posting an interim status message within ~10–20 seconds while `isRunning` in `agents --json` stays `true` until finished). Exit codes and JSON `state` values for wait commands:

- `state: "done"` (exit code `0`): current turn finished normally;
- `state: "needs-you"` (exit code `0`): current turn paused with pending user requests; scripts should inspect `"state"` in JSON;
- `state: "timeout"` (exit code `1`): local wait timed out; **the remote task keeps running and is not cancelled**—run `grokbot wait` again with the same `--nonce` to keep waiting (or call `readAttachmentText` to check whether target output files already exist);
- `state: "error"` (exit code `1`): the remote turn failed (details in the JSON `"error"` field);
- Local `Ctrl-C` returns exit code `130`. Only `grokbot stop` cancels the remote run.

### Uploading Files (Including Directory Trees) and Reading Outputs

`--attach` keeps only the basename (`filepath.Base`), not local directory hierarchy (`256 MiB` max per file, repeatable). Pass `--attach` multiple times for a few flat files; for directory trees (such as `internal/...`) or many files, pack into a `tar.gz` archive first (use `git archive --format=tar.gz -o src.tar.gz HEAD` only when all edits are committed and no sensitive files are tracked; otherwise use `tar -czf` excluding `.git` and build outputs), and instruct the cloud bot to extract into `/tmp/<task>/` or `/workspace/<project>/`, compile/run, and write outputs to a file.

Before archiving, verify tracked files contain no environment config files, private keys, scripts or container definitions with plaintext credentials, or real production data archives. If the repository tracks such files, do not run `git archive HEAD`; use `tar -czf` with `--exclude` and generate minimal stub config files on the cloud host after extraction.

Read cloud-generated text or JSON files through the gateway (automatically wakes a sleeping host; `readAttachmentText` returns up to ~`64 KiB` per call):

```bash
grokbot call readAttachmentText --body '{"path":"/tmp/check/fuzz-report.json"}'
```

When the response returns `"truncated": true`, read remaining data in chunks with `readAttachmentChunk` using `offset` and `length` (see [collaboration-and-artifact-patterns.md](references/collaboration-and-artifact-patterns.md)).

### Multi-Bot Collaboration

For concurrent subtasks serving one goal, let a single cloud bot use its built-in background `subagent` workers. Create multiple independent bots only when you need isolated conversation contexts (such as blind debugging, independent code review, or comparing alternatives) or concurrent desktop screens, exchanging files via `/tmp/<task>/` (separate subdirectories for parallel writers) or `/workspace/<project>/`:

- For example, run tests asynchronously in `TmpProber` and an independent code review in `TmpReviewer`, write results to a shared directory, and then instruct one bot to read the other's report and cross-check findings;
- Or send messages directly between two bots with `grokbot agent-send --from <sender-bot> --to <recipient-bot> --wait`. Because the recipient bot can reply back to the sender on the cloud side, append "Output results directly in this session; do not send messages to other bots" when one-way synchronization or verification is intended to avoid triggering extra turns.

## Pending Requests (needs-you)

When `send --wait`, `wait`, `reply --wait`, or `allow/deny --wait` returns `state: "needs-you"`, run `grokbot pending --agent <name-or-id>` first to inspect pending cards:

| Card Type | Common Cause | Handling |
| --- | --- | --- |
| `widget` | Waiting for option selection | `grokbot reply [--agent <bot>] <index-or-option-text> --wait` |
| `local-tool` | Requests to run a command locally | Inspect command safety, then run `grokbot allow [--wait]` for this action only, or `grokbot deny --wait` to reject and continue cloud steps; use `--always` cautiously |
| `auto-review` | Blocked by an auto-review rule | Check reason, then run `grokbot allow --wait` or `grokbot deny --wait` |
| `meeting` / `desktop` | Credentials, secure forms, Routine confirmation, or desktop consent dialog | Not handled by CLI; prompt the user to act in the Grok Bot desktop app |

## References

- Multi-bot collaboration, cross-bot messaging, reading cloud files and images, `/workspace` persistence, and Routines / Webhooks: [collaboration-and-artifact-patterns.md](references/collaboration-and-artifact-patterns.md)
- Full subcommand options (including global flags `--lang`, `--config`, `--proxy`, `--debug`, `--json`), read-only `grokbot call [--backend]` methods, and proxy setup: [cli-and-rpc-reference.md](references/cli-and-rpc-reference.md)
