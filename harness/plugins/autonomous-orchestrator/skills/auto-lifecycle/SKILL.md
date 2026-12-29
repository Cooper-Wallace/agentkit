---
name: auto-lifecycle
description: "Use whenever executing feature tasks, bug fixes, post-run log reviews, or iterative user feedback adjustments across Orchestrator (Carbon) / Gemini Carbon / Orchestrator (Argon) / Gemini Argon / Orchestrator (Neon) / Gemini Neon / Gemini Helium / Gemini Hydrogen / Opus 5.5 / Sonnet 5.5 root orchestrators and Helium/Hydrogen/Flash subagents with automated test verification, and adversarial diff review."
---

# Autonomous Multi-Model Lifecycle Runbook

This skill teaches the Root Orchestrator (Orchestrator (Carbon), Gemini Carbon, Orchestrator (Argon) [Enterprise], Gemini Argon [Enterprise], Orchestrator (Neon), Gemini Neon High/XHigh, Gemini Helium High/XHigh, Gemini Hydrogen High/XHigh, Claude Opus 5.5, or Claude Sonnet 5.5) how to execute features autonomously under Auto mode without human micro-management, while guaranteeing zero trunk contamination, quota headroom awareness, and rigorous adversarial verification.

---

## The 4-Phase Lifecycle

```mermaid
flowchart LR
    P1["Phase 1: Ingest & Task DAG<br/>(Orchestrator (Carbon/Neon) / Gemini Neon / Opus 5.5)"] --> P2A["Phase 2: Worker A [complexity: med]<br/>(Backend & Tests)"]
    P1 --> P2B["Phase 2: Worker B [complexity: low]<br/>(Pure-Edit UI/Docs)"]
    P2A --> P3["Phase 3: Adversarial Review<br/>(Orchestrator (Carbon/Neon) / Gemini Neon / Opus 5.5)"]
    P2B --> P3
    P3 --> P4["Phase 4: Promotion & Vault Handoff<br/>(PR + Vault + Worker Cleanup)"]
```

### Phase 1: Contract Freeze, Offline Ingestion & Task DAG (Root Orchestrator)
1. **Analyze Requirements, Offline User Directives & Cross-Repo Context**:
   - **Offline User Input & Task Queue Ingestion**: Inspect the Obsidian AgentVault at `$HOME/Documents/AgentVault` (or `$HOME/AgentVault`) via `agentkit vault ingest` and query the deterministic ready queue via `agentkit task ready --json` (running `agentkit task sync` if `SessionStart` noted a background refresh in flight). Incorporate pending directives and open GitHub-linked epics directly into `plan.md`. Move processed input notes to `User-Input/processed/`.
   - **Cross-Repo Contracts & Project Context**: Read `$VAULT/Projects/<project>.md` for living architecture constraints and active task status. Query cross-repo contracts, shared schemas, and system boundaries across the 4-layer workstation stack (`riced-linux`, `server-setup`, `workstation-setup`, `agentkit` [CLI `agentkit`], `repokit`).
   - When inspecting sibling repositories, use `repomix` AST compression (`repomix` MCP or `repomix --compress`) to retrieve structural skeletons without bloating context.
   - Inspect local project files, existing tests, and architecture constraints.
2. **Quota Headroom & Design Panel Pre-Check**:
   - Run `agentkit quota status` before freezing large DAG or `/swarm` fan-outs to ensure target quota groups (Gemini, Claude, Carbon/Argon) have sufficient headroom (>15%).
   - For high-complexity or cross-repo architectural decisions, run `agentkit quota resolve-panel --harness antigravity --json` to select diverse healthy reviewer seats before launching a design review panel.
3. **Draft Plan Artifact**: Create an executable markdown plan in the artifact directory (`brain/<conversation-id>/plan.md`).
   - Define exact files to modify.
   - Define test contracts and acceptance criteria using stable Acceptance Criteria IDs (`AC-<DOMAIN>-<N>`) paired with verification methods (`unit`, `property`, `integration`, `oracle`, `CI`, `manual`), and requiring **Guarded Failure & Safe Degrade Coverage** (every feature or bugfix test suite must include at least one guarded failure, validation rejection, or safe degrade-mode test alongside happy-path tests).
   - Outline subtask DAG with explicit complexity tiers (`[complexity: low|med|high]`) for parallel worker execution.
4. **Branch Isolation (One Branch Per Change)**: Ensure the active branch is a dedicated short-lived feature branch (`feat/<name>`, `fix/<name>`, `docs/<name>`, `refactor/<name>`, `test/<name>`) branched directly from `origin/main`. Before creating a feature branch or isolated worktree, agents MUST run `git fetch origin main` and branch from `origin/main` (`git worktree add -b feat/<name> <path> origin/main`) so worktrees are never branched from a stale local `main` after GitHub web UI merges. Never stack unrelated changes or accumulate multiple features on the same branch.
5. **Contracts-First Phase 0 (Before Parallel Fan-Out)**: Land one sequential setup commit containing new dependency/lockfile changes, shared interfaces/types/typed errors, and mechanical architectural boundary checks (`import-linter`, ESLint `no-restricted-imports`, `ruff`) before launching concurrent worktree workers.

### Phase 2: Autonomous Implementation (Worker Subagents & Two-Phase Execution)
1. **Delegation & Two-Phase Execution Discipline**:
   - In **`Orchestrator (Carbon)`**, **`Orchestrator (Neon)`**, or **`Orchestrator (Argon)`** two-phase Plan & Execute mode (`exit_plan_mode`), the fast post-plan execution turn (`Gemini Helium` default executor, fallback `Gemini Hydrogen` or `Gemini Neon`) may apply the approved plan directly or dispatch parallel subagents across disjoint file sets.
   - In **standalone Root Orchestrator** sessions (`Gemini Carbon`, `Gemini Argon`, `Claude Opus 5.5`, `Claude Sonnet 5.5`), ALL code, test, and UI edits (including initial implementation as well as iterative tuning after user review feedback) MUST be executed by subagents (`Workspace: "inherit"` or `"share"`), never directly in the root session.
2. **Complexity-Aware Model Tiering**:
   - **`low`**: Launch with `Model: "flash_lite"` (file moves/renames, mechanical find-replace, formatting, doc typos, simple one-command inspection).
   - **`med`**: Launch with `Model: "flash"` (feature code, tests, localized refactors).
   - **`high`**: Launch with `Model: "flash"` (cross-module refactors, complex debugging, security), with escalation to `Model: "pro"` (Gemini Carbon / Gemini Argon) for architecture, multi-repo design, or adversarial review when Carbon/Argon quota is healthy (>15%). Subagents also support direct enabled Gemini model selections (e.g., `Gemini Helium (High)`, `Gemini Neon (High)`) on personal Google accounts.
   - Prefix every subagent prompt with the complexity tag: `[complexity: low|med|high]` (and `[task: ak-xxxx]` when executing a tracked `agentkit task` node so `guard-task-files` can verify disjoint `--files` ownership).
3. **Automated Fallback & Wrap-Up Protection**:
   - `quota-guardian` automatically monitors quota via `RetrieveUserQuotaSummary` and reroutes subagents to healthy fallback groups if a group drops below 15%.
   - If all quota groups drop below 5%, `quota-guardian` denies further subagent delegation with `QUOTA WRAP-UP:`. Follow the graceful wrap-up protocol immediately (stop delegation, run tests, commit WIP, write `handoff.md`, advise user of reset time).
4. **Disjoint-File Parallel Worker Pool**: Split the Phase 1 DAG into parallel subagents partitioned by file domain (e.g., Worker A: Backend & Unit Tests; Worker B: Frontend/UI; Worker C: Architecture Docs) so workers execute in parallel without write contention.
5. **Automated Tool Output Token Suppression (Headroom CCR)**:
   - Note that `PreToolUse` automatically intercepts and wraps verbose test/inspection commands via `agentkit hook headroom-wrap` (`agentkit hook filter-and-wrap` -> `agentkit hook headroom-wrap`), compressing outputs >= 1,500 chars by 60-90%.
   - Full uncompressed outputs are cached locally at `~/.cache/antigravity-headroom/<hash>.txt` for reversible CCR retrieval via `read_file` when specific stack trace slices are required.
6. **Launch Worker Subagents in Isolated Worktrees**: Delegate coding and testing using `invoke_subagent`:
   - **Separate Worktrees for Concurrent Threads**: Always set `Workspace: "share"` (which provisions an isolated Git worktree) when inside a Git repository root to prevent `.git/index.lock` collisions, dirty working tree races, and write contention across concurrent threads. Concurrent workers must never operate in the same physical working directory simultaneously. Use `Workspace: "inherit"` with strictly disjoint file boundaries only when the active session workspace is `$HOME` rather than a repository root.
   - Pass the exact spec contract from Phase 1.
7. **Zero-Prompt Subagent Prompting & Atomic Commit Instruction**: Include explicit autonomy and commit constraints in every `invoke_subagent` prompt:
   - **One Commit Per Subagent**: Instruct each worker subagent: *"Upon verifying all changes pass automated tests, stage your modifications and produce exactly ONE atomic Conventional Commit (`git add <files>` and `git commit -m '<type>(<scope>): <short summary>'`). Do NOT leave uncommitted modifications or produce multiple messy WIP commits."*
   - **Pure-Edit Workers**: For workers modifying code, UI, or documentation without running tests/commands: *"Use ONLY `read_file` and `edit_file`. NEVER call `run_command`."*
   - **Test/Build Workers**: For workers running tests or build commands: *"Prioritize workspace-relative generic commands (`.venv/bin/pytest tests -v`, `git status`, `git diff`) when inside the repo root. Never use `cd ... && ...`, shell chains (`&&`, `;`, `|`), or `/path/to/.venv/bin/python3 -c ...` one-liners. Reserve absolute or `-C` paths only when cross-directory invocations from `$HOME` are required."*
   - **Installed-Docs Grounding**: For fast-moving frameworks (Next.js, Drizzle, Polars, Dagster, etc.), instruct workers to verify breaking APIs against locally installed docs/type definitions (`node_modules/*/dist/docs/`, `.venv/...`) before coding rather than relying on training-data assumptions.
   - Instruct workers: *"Return only a concise 10-line summary of files modified, commit hash/message, and test verification results."*
8. **Reactive Wakeup**: When the subagents complete, the agent harness reactively resumes the Root Orchestrator.

### Phase 3: Adversarial Critique & Self-Healing (Orchestrator (Carbon) / Gemini Carbon / Orchestrator (Argon) / Gemini Argon / Orchestrator (Neon) / Gemini Neon / Opus 5.5)
1. **Inspect Git Diff & Subagent Commits**:
   - Run `git status`, `git diff`, and `git log -n 1 --stat` to inspect changes and verify that each worker subagent produced a single atomic Conventional Commit representing its completed deliverable without uncommitted working tree residue.
2. **Audit Checkpoints**:
   - Review logic against edge cases, error handling, and potential race conditions.
   - Verify `AC-*` coverage against the Phase 1 plan, documenting any unverified scope or deferred checks in an explicit **Known Gaps** section.
   - Verify fail-fast startup checks (env validation reporting only variable names, storage/DB readiness, migration parity) and allow-listed structured JSON logging hygiene (no raw stack traces, SQL, file paths, secrets, or PII).
   - Explicitly distinguish dev/unit test runs from production-build and runtime smoke checks.
   - Verify that no secrets, `.env` files, or temporary scratch statements leaked.
   - Verify that commit messages comply with Conventional Commits 1.0.0 and represent a coherent, single unit of work.
3. **Self-Healing & User Review Feedback Loop**: When either the adversarial review OR the user reports a regression, tuning issue, or requested adjustment: the Root Orchestrator diagnoses the logs/diff and updates `plan.md`, but **MUST dispatch a subagent (`Model: "flash"`)** to implement the fix and update unit tests — never editing project files directly in the root session.

### Phase 4: Verification, Vault Memory Persistence & PR Promotion Gate
1. **Deterministic Quality Gate & Guarded Failure Standards**: Verify that the test suite passes locally. The `Stop` hook will reject session termination if tests fail or if the worktree is dirty. Ensure tests include guarded failure and safe degrade coverage.
2. **Obsidian AgentVault Persistence**:
   - Author a structured session handoff note to `$HOME/Documents/AgentVault/Sessions/handoff-YYYY-MM-DD-<topic>.md` (or run `agentkit vault handoff --topic <topic>`), detailing completed deliverables, active branch, test verification status, and next steps for offline review.
   - Mark completed task nodes via `agentkit task done <id> --commit <sha>` (optionally running `agentkit task sync --push` for linked GitHub epics and `agentkit task compact` to archive aged completed items).
   - Update the target project knowledge base in `$HOME/Documents/AgentVault/Projects/<project>.md`: check off completed milestones, and keep `![[Tasks/<project>]]` embedded for live task visibility.
   - If cross-repo contracts or architectural boundaries were modified, update `$VAULT/Architecture/` notes and visual JSON Canvas diagrams (`[[Architecture/Workstation-Stack.canvas]]`).
3. **Subagent & Worktree Cleanup**: First integrate or cherry-pick all verified worker commits from `share`/`branch` worktrees onto the active feature branch so no work is lost. Then selectively terminate finished ephemeral code workers via `manage_subagents(Action="kill", ConversationIds=[...])` (or `swarm(action="kill", ...)`). Do **not** blindly run `kill_all` when an idle reusable `browser` subagent is open—idle browser subagents cost zero tokens and preserve active tabs for follow-up UI verification.
4. **Push Feature Branch**:
   ```bash
   git push -u origin feat/<feature-name>
   ```
5. **Create Pull Request & Embed PR_BODY Audit Trail**:
   Use the GitHub CLI (`gh pr create`) or GitHub MCP to open a PR and verify check suites.
   > [!IMPORTANT]
   > **PR_BODY Audit Trail Requirement**:
   > The **Subagent Decomposition & Incremental Commit Trail** (`git log main..HEAD --oneline`) AND the **Phase 3 Adversarial Review Summary** MUST be embedded directly into the PR description (`PR_BODY`) when creating or updating the PR. Because repositories follow the Squash and Merge model (`PR_BODY` becomes the squash commit body on `main`), this guarantees that the full engineering audit trail is permanently preserved in git history.
   Write the PR description to a scratch file (`<brain>/<conversation-id>/scratch/pr_body.md`) via `write_file` (after running `git log main..HEAD --oneline` separately) and pass `--body-file` so `gh pr create` stays prefix-matchable without `$(...)` command substitution:
   ```bash
   gh pr create --title "feat(scope): concise description" --body-file <scratch>/pr_body.md
   gh pr checks
   ```
   The PR body file must include:
   - `### Summary`: High-level summary of changes
   - `### Subagent Incremental Commit Trail`: Literal commit lines from `git log main..HEAD --oneline`
   - `### Phase 3 Adversarial Review Audit`: Adversarial review summary, `AC-*` coverage status, and edge case verification
   - `### Verification`: Automated test verification details
   - `### Known Gaps`: Any unverified scope, deferred checks, or `None`

   Post any subsequent adversarial review adjustments to the PR using `gh pr comment` or `gh pr edit <num> --body-file <scratch>/pr_body.md`.
6. **Human-Only Trunk Promotion Gate**: Autonomous agents MUST NEVER execute `gh pr merge`, enable GitHub auto-merge, or automate trunk merging. Phase 4 concludes by presenting the PR URL and verification report to the user for human review and manual squash merge via the GitHub web UI once all quality gates pass.
