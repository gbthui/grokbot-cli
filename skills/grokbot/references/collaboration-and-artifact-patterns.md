# Multi-Bot Collaboration, Cloud File Reads, and Routines

## Multi-Bot Independent Collaboration

When splitting a single goal into concurrent subtasks (such as searching multiple sources or inspecting separate directories), let one cloud bot use its built-in background `subagent` workers instead of creating multiple sessions and uploading files repeatedly. Create separate bots only when you need:

- Isolated conversation contexts to avoid confirmation bias (such as blind debugging, independent code review, or comparing multiple approaches);
- Separate desktop screens to drive browser or GUI actions simultaneously;
- Separate session lifecycles across unrelated tasks.

All bots under the same account share the cloud computer's filesystem: use `/tmp/<task>/` for one-off tasks (with per-bot subdirectories for parallel writers to avoid overwrites) and `/workspace/<project>/` for ongoing projects. When independent judgment matters, include only source files, input/output samples, or observed behavior in the prompt—omit local hypotheses.

Example two-session workflow (test execution + independent code review):

```bash
grokbot create TmpProber "Run tests and cover edge cases"
grokbot create TmpReviewer "Review source code independently and cross-check test results"

# Step 1: Pack target files (exclude .git, build outputs, and sensitive configs; use git archive HEAD only if changes are committed and no sensitive config is tracked), then send asynchronously to both bots
tar --exclude=.git -czf src.tar.gz <target-dir-or-files>
grokbot send --agent TmpProber --attach src.tar.gz --json "Extract to /tmp/audit/prober/, run tests and add edge-case checks, and write the report to /tmp/audit/prober/report.json."
grokbot send --agent TmpReviewer --attach src.tar.gz --json "Extract to /tmp/audit/reviewer/, review the source code independently, and write your full findings to /tmp/audit/reviewer/review.md."

# Step 2: Return immediately so local work can continue; wait later by each clientNonce or run both waits in separate background processes (do not chain multiple long-timeout waits in one command)
grokbot wait --agent TmpProber --nonce <proberNonce> --timeout 240 --json
grokbot wait --agent TmpReviewer --nonce <reviewerNonce> --timeout 240 --json

# Step 3 (optional): Ask one bot to read the shared output file from the other for cross-checking
grokbot send --agent TmpReviewer --wait --timeout 180 "Read /tmp/audit/prober/report.json and verify whether your code review missed any issues observed during testing."

# Delete temporary bots once done and confirm none remain
grokbot delete --agent TmpProber
grokbot delete --agent TmpReviewer
grokbot agents
```

## Cross-Bot Messaging (`agent-send`)

Two bots can message each other directly (backed by `SendGrokBotAgentMessage`):

```bash
grokbot agent-send --from TmpProber --to TmpReviewer [--reply-to <entry-id>] --wait --timeout 180 --json "Check the reconnect edge case in /tmp/audit/prober/report.json; output results directly in this session and do not reply back to TmpProber."
```

Notes:
- Neither `agent-send` nor `grokbot send --from <sender> --to <recipient-bot>` supports `--attach`; upload local files via `grokbot send --attach` or write to a shared directory first.
- `agent-send --json` returns `clientNonce` (equal to `messageId`) and the recipient UUID `toAgentId` (`agentId` when `--wait` is passed). If `--wait` times out, resume waiting with `grokbot wait --agent TmpReviewer --nonce <clientNonce>`.
- On the cloud side, a recipient bot can reply back to the sender (`[to bot ...]`). Unless instructed otherwise, the recipient often sends a reply that wakes the sender for extra turns; when no reply is needed, state in the prompt not to message back, or run `grokbot stop --agent <sender>` if a reply turn already started.

## Reading Cloud Files and Images

Both Temporal bots and sandbox gateways under the same account access the same cloud host filesystem. `readAttachmentText` and `readAttachmentChunk` read through the gateway and wake the host automatically if it is asleep.

Small text or JSON files (observed single-call limit ~`64 KiB`):

```bash
grokbot call readAttachmentText --body '{"path":"/tmp/check/env-and-capabilities.md"}'
```

Responses include `bytes`, `kind: "text"`, `text`, and `truncated`. When output exceeds `64 KiB` and returns `"truncated": true`, read remaining bytes with `readAttachmentChunk` using `offset` and `length` (returns `bytesBase64` and `totalSize`):

```bash
grokbot call readAttachmentChunk --body '{"path":"/tmp/check/fuzz-report.json","offset":65000,"length":32768}'
```

To download images or attachment cards returned in bot replies (`message.type: "attachment"`, paths typically shaped like `file:///home/box/agent-data/agents/<botId>/assets/<hash>.png`), take the sender's `author.id` (or target bot UUID) from `tail --json` or `wait --json` and request temporary download URLs from the backend:

```bash
grokbot call --backend ResolveGrokBotAttachmentReads --body '{"agentId":"<botUUID>","paths":["<source-path>"]}'
```

## `/workspace` Persistence, Long-Lived Sessions, and Routines / Webhooks

For multi-turn projects or automated scheduled/webhook execution while the local computer is asleep or offline, create a long-lived bot paired with `/workspace` instead of a disposable `Tmp*` bot:

1. **Directory Retention**:
   - `/workspace` and `/home/box` reside on a separate persistent disk and survive sleep and routine updates. When the cloud computer is replaced or reset, `/tmp`, manually installed OS packages, `node_modules`, Python `venv`, and directories under `/workspace` named `dist`, `build`, `out`, `coverage`, `target`, dot-prefixed cache directories (`.cache`, `.next`), `browser-cdp`, and `screenshots` may be wiped.
   - Keep long-lived scripts, logs, and data under ordinary names in `/workspace/<project>/`, and pull important outputs back locally or commit them to Git. When installing tools under `/workspace/toolchains/`, avoid the wiped directory names above, keep installer archives under `/workspace/toolchains/archives/`, and load via `. /workspace/toolchains/env.sh`.
   - Deleting a bot does not remove files it wrote under `/workspace`; remove unused directories manually.

2. **Cloud Skill and Routine Setup Order**:
   - Validate the prompt and output format in a regular turn first: simple scheduled or event-triggered tasks can be saved directly as a `Routine`; for multi-step workflows or reuse across multiple bots, follow the standard order of saving a cloud `Skill` first and invoking it from the `Routine`.
   - Only a bot's **main session** can save cloud `Skill` entries or create/modify `Routine` configs; background `subagent` workers lack permission, and saving changes may raise a confirmation card (`needs-you`). Private account Skills are shared across bots on the account; external service integrations require completing authorization in the desktop app.
   - Do not configure recurring schedules or event triggers on a temporary bot: `grokbot delete` permanently deletes that bot's conversation history, memory, attachments, and all configured Routines. To collapse it from the desktop sidebar without stopping Routines, hide the session in the desktop app instead.

3. **External Webhook Triggers**:
   - Ask a long-lived bot in its main session to add a webhook trigger to a Routine, then copy the generated `POST` URL and Bearer `key` from the **Routine detail panel in the Grok Bot desktop app** (cloud bots cannot read that key).
   - An HTTP `200` returned to a `POST` request from an external script or CI (with `Authorization: Bearer <key>` and an optional JSON body) **only confirms the cloud host accepted the request and started the run; it does not return execution output synchronously in that HTTP response**.
   - Specify an explicit output target in the Routine instructions (such as writing to `/workspace/<project>/latest-report.md` for later retrieval, or posting to the bot session / linked notification channel). For large payloads, write inputs to a cloud-readable path before calling the webhook.

4. **Run Quotas and Cancellation**:
   - Limits: `50` routines per bot, last `20` run records retained per routine, `5`-minute minimum interval, and account quotas of `300` runs/hour total and `200` runs/hour per routine. Exceeding the quota returns `Automation run rate limit exceeded` without automatic retries; clicking `Test` in the desktop app runs the routine and counts toward quota.
   - Background Routine runs cannot answer login dialogs, CAPTCHAs, or secure forms on their own; they pause and notify the user.
   - Exiting the local CLI or hitting local `--timeout` never stops the remote run; execute `grokbot stop --agent <name>` to cancel an active run.
