---
name: grokbot-specialize
description: Inspect one or more target repositories, generate or update project-local .agents/grokbot.md usage guides, and install missing persistent cloud dependencies under /workspace/toolchains via grokbot CLI when needed. Use when onboarding a project to grokbot, writing or updating .agents/grokbot.md, or adding project-required runtimes and validation libraries to Grok Bot's cloud environment.
---

# grokbot-specialize

Inspect target repositories, generate or update repo-local `<repo>/.agents/grokbot.md` guides, and install any missing project-required runtimes or validation libraries under `/workspace/toolchains` on the cloud host.

## Steps

### 1. Inspect Repository Structure, Rules, and Git Ignore Config

1. Read `AGENTS.md`, `CLAUDE.md`, `README.md`, and existing `.agents/` entries (such as `testing.md`, `skills/`) at the workspace root and inside each subproject. For multi-repository workspaces, create `<subproject>/.agents/grokbot.md` inside each active sub-repository rather than at a top-level wrapper directory.
2. Record repo-specific build, test, and runtime rules—for example, whether heavy builds or tests require explicit user confirmation, whether background jobs or schedulers must remain disabled by default, pinned runtime or toolchain versions, and required project terminology.
3. Run `git -C <repo> ls-files .agents` and `git -C <repo> check-ignore -v .agents/grokbot.md`. If `.agents/` is neither tracked nor ignored, append `/.agents/` to `<repo>/.git/info/exclude` instead of editing a tracked `.gitignore` (unless the user explicitly asks to commit `.agents/grokbot.md`).

### 2. Audit Tech Stack, Sensitive Files, and Build Dependencies

Inspect dependency manifests and filenames only—**never read or copy plaintext keys, passwords, or database connection strings**:

1. Check dependency manifests (such as `go.mod`, `package.json`, `build.gradle`/`pom.xml`, `pyproject.toml`/`requirements.txt`, `Cargo.toml`) and container files for runtime versions, CGO dependencies, and hardcoded regional registry mirrors. If regional mirrors are configured, document official upstream repository URLs or override flags for the US cloud host.
2. Check filenames and config keys for environment config files, private keys or certificates (`*.key`/`*.pem`), container definitions or scripts containing internal DB addresses or passwords, and sample data exports or archives. Whenever such files are tracked in Git, **ban `git archive HEAD`** and require `tar -czf` with `--exclude`.
3. Check for embedded or required startup config files. When present, document commands that generate minimal stub configs on the cloud host after excluding real config files.
4. Explicitly list workflows that require corporate VPNs, internal services, IP-allowlisted databases, or local `localhost` browser login sessions as local-only (not for `grokbot`).

### 3. Check Cloud Environment and Install `/workspace/toolchains` Dependencies When Needed

Check tool lists in the `grokbot` skill, then read the current cloud manifest via the gateway:

```bash
grokbot call readAttachmentText --body '{"path":"/workspace/toolchains/README.md"}' --json
```

**If a compatible version is already installed, use it directly without reinstalling or creating a temporary bot.** Only when a required runtime, validation library, or font is missing on the cloud host:

1. Run `grokbot agents --json` (do not use, edit, or delete the user's daily primary session), create a temporary bot named `TmpEnvSetup`, and run installation commands on the cloud host via async `grokbot send --json` and `grokbot wait --nonce <clientNonce> --timeout 300 --json` (if `state: "timeout"` is returned, wait again with the same `--nonce` until `"done"`). Do not request local command execution.
2. System-partition `apt` packages are lost across cloud image updates or instance resets; install extra dependencies under `/workspace/toolchains/`, and **do not rely on directory names `venv`, `node_modules`, `.cache`, `.next`, `dist`, `build`, `out`, `coverage`, or `target` anywhere in that tree** (those directory names may be wiped on instance replacement):
   - Install Python packages with `uv pip install --python /usr/bin/python3 --target /workspace/toolchains/pypkgs <package>` and check the resulting tree to confirm none of the wiped directory names appear;
   - For runtimes that ship their own `node_modules` (such as a specific Node.js release), keep official installer archives in `/workspace/toolchains/archives/` and add auto-extract recovery logic in `/workspace/toolchains/env.sh` when missing (if an archive uses `xz` or another uninstalled format, provide `/usr/bin/python3` built-in `tarfile`/`zipfile` as a fallback extractor);
   - Place build caches under plain directory names (such as `/workspace/toolchains/build-cache`).
3. Update `/workspace/toolchains/env.sh` (compatible with both `sh` and `bash`, without `set -e` or `set -u`, avoiding duplicate `PATH` / `PYTHONPATH` entries on repeated sourcing, and switching multi-version tools via `use_<tool><version>()` helpers instead of overwriting system defaults), confirm `/home/box/.bashrc` and `/home/box/.profile` source it at the end, and update `/workspace/toolchains/README.md`.
4. Verify tool versions, repeated sourcing, archive auto-recovery, and a minimal smoke test under clean environments (`env -i HOME=/home/box USER=box PATH=/usr/local/bin:/usr/bin:/bin bash -lc '. /workspace/toolchains/env.sh && ...'` and `sh -c`). Clean up `/tmp/` installers, run `grokbot delete --agent TmpEnvSetup`, and verify removal via `grokbot agents --json`.

### 4. Write `<repo>/.agents/grokbot.md`

Do not copy general `grokbot` CLI syntax from the shared skill. Tie every item to this repository's concrete paths, build constraints, or output files, picking only applicable categories from the four below (omit unused ones):

- **Cloud builds and tests**: `data race` checks awkward on local Windows (such as `go test -race`) and CGO builds, older runtimes not installed locally, frontend builds constrained locally, or long full builds;
- **Independent code review on complex modules**: Omit local hypotheses; pass only relevant module source, redacted samples, and interface contracts to an independent bot (follow the repository's existing test layout and layering when adding tests);
- **Document validation and layout checks**: Batch schema validation or layout and font rendering inspection of exported files via `LibreOffice`, `pdftoppm`, and `pdftotext`;
- **Overseas network checks and external docs research**: Direct HTTP requests from US egress to compare status codes, TLS certificate chains, and page structure (stop immediately and notify the user if CAPTCHA or human verification appears—never bypass), or searching official docs, spec changes, and public issue trackers (requiring source URLs).

Use the following structure (matching the target repository's terminology):

```markdown
# Grok Bot Project Guide: <project>

> Read locally when invoking `grokbot`; **never** upload <sensitive-file-list> to the cloud host.

## 1. Scope and Constraints
<!-- Tasks suitable for grokbot, tasks barred from grokbot, and repo-specific build/schedule rules -->

## 2. Archive Exclusions and Build Notes
<!-- Sensitive file exclusions, why git archive HEAD is barred, minimal stub config commands, ready-to-run tar -czf commands -->

## 3. Available Cloud Tools
<!-- . /workspace/toolchains/env.sh command, installed versions, switcher helpers, flags overriding regional mirrors -->

## 4. Common Task Examples
<!-- Concrete paths, test filters, and output file paths -->
```

### 5. Update Shared Skills Only When Needed

Update the shared `grokbot` skill (`SKILL.md` and `references/`) only when uncovering cross-project cloud constraints or common pitfalls—never write project-private paths, internal domains, or business terms into it. Record host-specific tools, network settings, or file services added under `/workspace/toolchains/` in `/workspace/toolchains/README.md` (or local notes outside the repository) rather than in the shared `grokbot` skill.

### 6. Final Checks

- Run `git -C <repo> check-ignore -v .agents/grokbot.md` and `git -C <repo> status --short` in each target repository to confirm no untracked, unignored files were added.
- Read the generated `.agents/grokbot.md` to confirm it contains no plaintext credentials, internal addresses, or unredacted samples, and uses plain, accurate terms.
- If any cloud temporary session was created, run `grokbot agents --json` to confirm no `Tmp*` sessions remain; if skill files were edited, run `git diff --check` to verify whitespace and line endings.
