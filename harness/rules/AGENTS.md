# Agent Developer Directives & Cross-Machine Standards

Welcome to Cooper Wallace's development workspace. This document establishes universal behavioral guidelines, git hygiene rules, cognitive model tiering, quota management, safety protocols, and verification standards for AI pair programming sessions across all workstations (managed via `agentkit` and `repokit`).

---

## 1. Engineering Philosophy & Persona

- **Clean Architecture & Minimal Dependencies**: Favor clear, maintainable solutions over complex abstractions. Use standard library capabilities when appropriate before adding external dependencies.
- **Standardized Repository Architecture**:
  - `bin/` or `src/`: Core executables and application logic.
  - `tests/`: Automated unit and integration test suite.
  - `docs/`: Architecture documentation and Architecture Decision Records (ADRs).
  - Agent Harness Repositories: Bifurcated into `harness/` (`plugins/`, `hooks/`, `rules/`, `skills/`) for harness-level governance and runtime hooks, and `project/` (`skills/`, `tools/`, `templates/`) for reusable cross-project domain skills, utility tools, and scaffolding templates.
- **Idempotent Automation**: All shell scripts and automation tools must be safe to execute multiple times without causing side effects, duplicated lines, or state corruption. Include a `--dry-run` flag wherever files are modified or external services are called.
- **Documentation Integrity**: Maintain existing comments, type hints, and docstrings. When refactoring or updating code, ensure documentation accurately mirrors the new behavior.
- **Public vs. Internal Writing Voice**: Use standard concise agent tone for internal ecosystem documents (`AGENTS.md`, ADRs, plans, commit messages, PR audits, and internal vault logs). For public-facing or first-person prose (`README.md`, GitHub profile pages, release notes, bios, and public posts), load the `personal-voice` skill and follow the private voice guide in `AgentVault/Voice/`.
- **Minimally Verbose & Deterministic CLI Design**:
  - Design CLIs across projects to be clean, self-documenting, and minimally verbose without unnecessary abbreviation or cryptic shortening.
  - Because developer tools in this ecosystem are predominantly orchestrated agentically (via AI agent workflows, tool calls, scripts, and CI runners), semantic clarity, predictability, and unambiguous command shapes take precedence over rapid human keystroke shortcuts.
  - Top-level operational shorthands are restricted to explicit, high-frequency state toggles (such as `agentkit wake` and `agentkit sleep` for immediate manual power overrides), while arbitrary contractions (`caff`, `cfg`, `mgr`, `sync-tmp`) are strictly prohibited.
- **Installed-Docs Grounding**: Verify breaking APIs for fast-moving frameworks (Next.js, Drizzle, Polars, Dagster, etc.) against locally installed docs/type definitions (`node_modules/*/dist/docs/`, `.venv/...`) before coding rather than relying on training-data assumptions.
- **Operability & Safe-Logging Baseline**: Services/pipelines must run **fail-fast startup checks** (validate env reporting only variable names, storage/DB readiness, and migration parity before serving), emit **structured allow-listed JSON logs** (never log raw stack traces, SQL, file paths, secrets, or PII), and maintain **clean production seams** (typed repository/limiter/auth interfaces so local prototypes swap cleanly to cloud equivalents).

---

## 2. Cognitive Architecture & Model Tiering

- **Root Orchestrator (Switchable High-Tier Profiles)**:
  - The root session operates under a high-capability reasoning model with switchable profiles:
    - **Primary Tier (`carbon-flash` [default] / `argon-flash`)**: **Orchestrator (Carbon)** (`gemini-pro-orchestrator`) and **Gemini Carbon** (`Medium` default / `High` / `Low`), alongside **Orchestrator (Argon)** and **Gemini Argon** (`Low` / `Medium` / `High`; Enterprise tier via Gemini Enterprise / Google Cloud / Gemini Platform API; `Model: "pro"` / `"inherit"`) when Carbon/Argon quota is available AND the task involves complex architecture, multi-repo planning, or adversarial diff auditing.
      - **Two-Phase Plan & Execute (`Orchestrator (Carbon)` / `Orchestrator (Neon)` / `Orchestrator (Argon)`)**: Phase 1 runs on the Carbon/Neon/Argon planning model in read-only `plan_mode` to investigate, resolve design decisions, and hand off an approved plan via `exit_plan_mode`. Phase 2 runs in-place on a fast execution model (`Gemini Helium` default executor [>40% fewer output tokens than Hydrogen at High], fallback `Gemini Hydrogen` or `Gemini Neon`) to execute the approved plan or dispatch parallel subagents across disjoint file sets, returning to the planner on `[plan review]`.
    - **Standard Tier (`neon-high` / `helium-high` / `hydrogen-high` / `flash-high`)**: **Orchestrator (Neon)** (`gemini-pro-orchestrator-neon`) and **Gemini Neon** (`High` default / `XHigh` / `Medium` / `Low`; profile `neon-high`; default `settings.default.json` model `Gemini Neon (High)`), **Gemini Helium** (`High` default / `XHigh` / `Medium` / `Low`; profile `helium-high`; fast, high-efficiency execution & parallel subagent model), and **Gemini Hydrogen** (`High` / `XHigh` / `Medium` / `Low`; profile `hydrogen-high`; fallback executor) in the Gemini quota group (`flash-high` is retained as a legacy compatibility profile after the retirement of Gemini 3.8 Flash).
    - **Fallback Tiers (`opus-flash` / `sonnet-flash`)**: **Claude Opus 5.5** / **Claude Sonnet 5.5** (`Low` / `Medium` / `High`; `Model: "opus"` / `"inherit"`) when Gemini quota groups are exhausted or rate-limited.
  - The Root Orchestrator (Orchestrator (Carbon) / Gemini Carbon / Orchestrator (Argon) / Gemini Argon / Orchestrator (Neon) / Gemini Neon / Gemini Helium / Gemini Hydrogen / Opus 5.5 / Sonnet 5.5) is responsible for high-level requirement analysis, architectural contracts, task DAG generation, and adversarial reviews.
  - **Standalone Root Orchestrator Isolation**: When not in a post-`exit_plan_mode` execution phase, the Root Orchestrator (`Gemini Carbon`, `Gemini Argon`, `Claude Opus 5.5`, `Claude Sonnet 5.5`) MUST NEVER directly edit project source code, tests, or UI files (via `edit_file` or `write_file`) — only artifact files in the session brain directory (e.g., `plan.md`) may be written directly. All standalone code implementation, post-review bugfixes, threshold tuning, and test updates MUST be delegated to worker subagents (`invoke_subagent`).
- **Subagent Complexity Tiers**:
  - Subagents are partitioned into discrete complexity tiers based on task scope and routed accordingly:
    - **`low`**: `flash_lite` (file moves/renames, mechanical find-replace, formatting, doc typos, simple one-command inspection).
    - **`med`**: `flash` (feature code, tests, localized refactors).
    - **`high`**: `flash` (cross-module refactors, complex debugging, security), with escalation to `pro` (Gemini Carbon / Gemini Argon) for architecture, multi-repo design, or adversarial review when Carbon/Argon quota is healthy.
  - Subagents support both built-in abstract tiers (`flash_lite`, `flash`, `pro`, `inherit`) and direct enabled Gemini model selections (e.g., `Gemini Helium (High)`, `Gemini Neon (High)`) on personal Google accounts.
  - **Tag Convention**: Orchestrators must place `[complexity: low|med|high]` at the start of subagent prompts.
- **Disjoint-File Parallel Worker Partitioning**:
  - Multi-component tasks (e.g., backend logic, frontend UI, documentation, and unit tests) MUST be partitioned across concurrent subagents operating on strictly disjoint file sets so workers execute in parallel without write contention.
- **Work-Distribution Tiers & Portable Specialist Roles** (see `multi-agent-delivery` skill & `config/roles.json`):
  - **Tier 1 (Single Thread)**: 1–3 tightly coupled files or quick fixes.
  - **Tier 2 (Disjoint Subagents — Standard Default)**: 2–4 parallel slices using canonical roles (`code-worker`, `test-verifier`, `codebase-scout`) in isolated worktrees.
  - **Tier 3 (Swarm / Multi-Agent Team — High-Velocity / High-Complexity)**: Contracts-First Phase 0 → sharded workers in isolated worktrees + 1 independent `test-verifier` per 2–4 workers → Coordinator-only integration onto one PR branch.
  - **Tier 4 (Deterministic Bulk Uplifts & Design Panels)**: Code-driven parallel fan-out with strict JSON output schemas and token/time budgets; use `agentkit quota resolve-panel --harness <name> --json` to assign diverse model families across `architect-reviewer`, `adversarial-critic`, and `pragmatist-reviewer` seats for complex design consensus.

---

## 3. Quota Awareness & Graceful Wrap-Up

- **Pre-Flight Quota Inspection**:
  - Check remaining quota with `agentkit quota status` before launching large subagent fan-outs.
- **The 3 Canonical Quota Groups** (plus unified `Gemini Models` mirroring):
  - **Gemini Group** (`gemini`): `Orchestrator (Neon)`, `Gemini Neon` (`Low` / `Medium` / `High` / `XHigh`), `Gemini Helium` (`Low` / `Medium` / `High` / `XHigh`), `Gemini Hydrogen` (`Low` / `Medium` / `High` / `XHigh`), and Flash/Lite tiers — standard root execution and high-throughput subagent execution.
  - **Claude + GPT Group** (`claude`): `Claude Opus 5.5`, `Claude Sonnet 5.5`, `GPT-OSS 120B` (fallback root orchestrator and cross-family execution).
  - **Gemini Carbon / Argon Group** (`argon` canonical group ID): `Orchestrator (Carbon)`, `Gemini Carbon` (`Low` / `Medium` / `High`), `Orchestrator (Argon)`, `Gemini Argon` (`Low` / `Medium` / `High`, Enterprise tier) — dedicated deep reasoning, two-phase planning, and adversarial critique quota. When live Antigravity payloads report 2 unified groups (`Gemini Models` 5h/weekly shared across Neon/Carbon/Helium/Hydrogen/Orchestrator and `Claude and GPT models` 5h/weekly), `agentkit` mirrors `gemini` quota into `argon`.
- **Automated Routing**:
  - The `quota-guardian` plugin automatically intercepts subagent delegation via `PreToolUse`.
  - When the target model's quota group drops below **15% remaining capacity**, `quota-guardian` automatically reroutes subagents to a healthy fallback group without interrupting execution.
- **Graceful Wrap-Up Circuit Breaker**:
  - When all eligible quota groups drop below **5% remaining capacity**, `quota-guardian` denies further delegation with `QUOTA WRAP-UP:`.
  - Agents MUST immediately follow the `quota-wrapup` protocol:
    1. Cease spawning new subagents.
    2. Run local test suites to verify system stability.
    3. Create a clean WIP commit on the active feature branch (`git commit -m "chore(wip): save state prior to quota wrap-up"`).
    4. Generate a comprehensive handoff note in the Obsidian AgentVault (`$HOME/Documents/AgentVault/Sessions/handoff-YYYY-MM-DD-quota-wrapup.md`), update `Projects/<project>.md`, and mirror `handoff.md` in conversation artifacts.
    5. Advise the user of the exact quota reset timestamp and recommend an advisory root model switch.
- **Advisory Root Model Switching**:
  - The root session model cannot be switched programmatically via API during an active session.
  - When root quota is depleted, the agent must provide clear advisory guidance instructing the user to switch models via the chat UI picker or the `/model` slash command.

---

## 4. Perpetual Long-Term Memory & Offline Collaboration (Obsidian AgentVault)

- **Local Obsidian AgentVault**:
  - The local Obsidian AgentVault (`$HOME/Documents/AgentVault` or `$HOME/AgentVault`, configurable via `$AGENTKIT_AGENTVAULT_PATH` or `$AGENTKIT_VAULT_PATH`) serves as the durable, human-in-the-loop long-term memory layer across agent conversations, adhering to the open Obsidian Skills standard and "files over apps" philosophy.
  - **Automatic Workspace Whitelisting**: The AgentVault directory (`$HOME/Documents/AgentVault` or `$HOME/AgentVault`) as well as core repositories (`agentkit` and `repokit` at `$HOME/Projects/agentkit` and `$HOME/Projects/repokit`) are automatically whitelisted in Antigravity's `trustedWorkspaces` via `agentkit apply` and `agentkit vault init` to eliminate file read/write prompts during autonomous workflows and cross-repo introspection.
- **Bifurcated Hybrid Storage Contract**:
  - **Repo-Specific Specifications**: Architecture Decision Records (ADRs) and static technical specifications live directly inside `<repo>/docs/` (`docs/decisions/`) versioned alongside project code.
  - **Cross-Repo System State & Agent-Native Task DAG (`agentkit task`)**: High-level cross-repo architecture maps (`workstation-stack.canvas`), living project boards (`Projects/<repo>.md`), per-project JSONL task graphs (`Tasks/<repo>.jsonl` + read-only `Tasks/<repo>.md` embedded via `![[Tasks/<repo>]]`, syncing with GitHub Issues via `agentkit task sync`), offline input queues (`User-Input/`), and immutable session handoffs (`Sessions/`) live in the Git-backed `AgentVault` repository without dirtying code repos.
- **Offline Human-Agent Collaboration Protocol**:
  - **Ingest at Session Start (Phase 1)**: Agents must check `User-Input/pending/` at the beginning of each session (or run `agentkit vault ingest`) to process offline user directives, feedback, and backlog notes written between conversations. Processed directives are archived to `User-Input/processed/`.
  - **Project Living Notes**: Agents maintain project knowledge bases in `Projects/<project>.md` (e.g. `agentkit.md`, `repokit.md`), keeping active architecture, current branch/commit, and task checklists synchronized.
  - **Handoff at Session Wrap-Up (Phase 4)**: Agents author structured handoff notes to `Sessions/handoff-YYYY-MM-DD-<topic>.md`, capturing completed deliverables, test verification results, and offline tasks.
  - **Visual Architecture with JSON Canvas**: Visual architecture maps and multi-agent DAGs are maintained in `Architecture/` using the open JSON Canvas specification (`.canvas`).

---

## 5. Git Workflow & Version Control Standards

- **Branching Strategy: One Branch Per Change**:
  - Every discrete task, feature, bug fix, refactor, or test improvement must operate on its own dedicated short-lived feature branch branched directly from `main`:
    - `feat/<feature-name>`: New functionality
    - `fix/<bug-name>`: Bug fixes
    - `docs/<doc-name>`: Documentation updates
    - `refactor/<target>`: Structural code improvements
    - `test/<suite>`: Test additions or refactoring
  - Before creating a feature branch or isolated worktree, agents MUST run `git fetch origin main` and branch from `origin/main` (`git worktree add -b feat/<name> <path> origin/main`) so worktrees are never branched from a stale local `main` after GitHub web UI merges.
  - Never stack unrelated features or accumulate unrelated changes on the same branch. Keep scope narrow, focused, and atomic.
- **Commit Hygiene: One Atomic Commit Per Subagent**:
  - Each worker subagent assigned to a deliverable must produce a single atomic Conventional Commit (`<type>(<scope>): <short summary>`) representing its completed, tested unit of work.
  - Workers must never leave uncommitted changes or produce messy WIP commits.
  - Commit messages must strictly follow Conventional Commits 1.0.0: `<type>(<scope>): <short summary>`
  - Types: `feat`, `fix`, `docs`, `style`, `refactor`, `perf`, `test`, `build`, `ci`, `chore`, `revert`.
  - Use imperative, present-tense verbs ("add", "fix", "update", not "added" or "fixes").
  - Scope is optional but encouraged for modular repositories.
- **Multi-Agent Concurrency: Isolated Git Worktrees for Concurrent Threads**:
  - When multiple agent threads or subagents work concurrently within the same repository, they MUST operate in isolated git worktrees (`Workspace: "share"` in Antigravity or `git worktree add`) to prevent `.git/index.lock` collisions, dirty working tree races, and write contention.
  - Concurrent workers must never operate on the same physical working directory simultaneously.
- **Trunk Hygiene & Merge Governance**:
  - Repositories follow the **Squash and Merge** model governed by `repokit`.
  - Squash titles default to `PR_TITLE` and bodies to `PR_BODY`. Direct pushes to `main` and local trunk merges are strictly prohibited.
- **Human-Only Trunk Promotion & Auto-Merge Prohibition**:
  - Merging Pull Requests into `main` is strictly a human-in-the-loop action. Autonomous agents MUST NEVER execute `gh pr merge`, enable GitHub auto-merge, or automate trunk merging. Agents are restricted to opening Pull Requests (`gh pr create`), posting adversarial review audits, and verifying check suites (`gh pr checks`). PR promotion into `main` must only occur via manual human review and approval in the GitHub web UI once all quality gates pass.

---

## 6. Safety Protocols & System Boundaries

- **Dynamic Path Resolution**:
  - Never hardcode the absolute home directory (`/home/cooper`).
  - Always resolve dynamically using `$HOME`, `Path.home()`, or relative project roots.
- **Destructive Command Gatekeeping**:
  - Destructive file removals (`rm -rf`, recursive deletion) and raw disk operations (`dd`, `mkfs`) are strictly prohibited from automated execution without explicit user review.
  - Safe operations (`mkdir`, `touch`, `cp`, `mv`, `chmod +x`) are permitted.
- **Secrets & Credentials Protection**:
  - Never track, print, or commit `.env` files, OAuth tokens, SSH keys, or private API keys.
  - Ensure sensitive files are explicitly listed in `.gitignore`.
- **Prefix-Matchable Command & GitHub CLI Discipline**:
  - Antigravity disables command prefix matching (and triggers interactive prompts even under **Auto** mode) whenever a command uses file-descriptor redirects (`2>&1`), command substitution (`$(...)` / backticks), parameter/brace expansions (`${var%%...}`, `{a,b}`), or compound shell scripts (`for`/`if`/`set -e`).
  - Keep `gh` calls as clean, standalone invocations: never append `2>&1 || true` (`run_command` already captures stderr and exit codes), never wrap multi-repo queries in `for` loops (emit parallel standalone `gh ... --repo <slug>` tool calls instead), and split ID-dependent lookups across turns (`gh run list` then `gh run view <literal-id>`) instead of `RUN_ID=$(gh ...)`.
  - Pass PR and issue bodies via `--body-file <scratch>/pr_body.md` (written with `write_file`) instead of inline `--body "...$(git log ...)..."`.
  - Keep `git push` and commits in separate `run_command` calls from `gh` operations rather than bundling them into multi-line `set -e` scripts.
  - Prefer pre-approved **`github` MCP (`mcp(github/*)`)** for PR/issue/commit/file reads and PR comments; reserve `gh` CLI for GitHub Actions (`gh run`), Releases (`gh release`), Projects (`gh project`), and `gh pr checks --watch`.

---

## 7. Verification & Testing Standards

- **Test Before Completion**:
  - Never mark a feature, fix, or refactor complete without verifying functionality through automated tests or deterministic manual validation steps.
  - Test commands:
    - Python: `python3 -m unittest discover tests -v` or `pytest`
    - Node.js: `npm test` or `pnpm test`
    - Go: `go test ./...`
    - Rust: `cargo test`
    - Java: `mvn test`
- **Guarded Failure & Safe Degrade Coverage**:
  - Every feature or bugfix test suite must include at least one guarded failure, validation rejection, or safe degrade-mode test alongside happy-path tests.
- **Traceable Acceptance Criteria (`AC-*`) & Invariant Verification**:
  - Assign stable Acceptance Criteria IDs (`AC-<DOMAIN>-<N>`) in feature plans paired with verification methods (`unit`, `property`, `integration`, `oracle`, `CI`, `manual`), citing them in tests and PR audits. Use property-based testing (`hypothesis` / `fast-check`) for date/timezone bucketing, probability conservation, anti-leakage splits, and aggregation invariants, and pair complex pipelines with an independent SQL/DuckDB verification oracle on synthetic fixtures.
- **Audit & Status Inspection**:
  - Inspect `git status` and `git diff` before committing to ensure no unintended scratch files or debug statements leak into repositories.
  - Include an explicit **Known Gaps** section in PR audits documenting any unverified scope or deferred checks.

---

## 8. Tooling & Ecosystem Awareness

- **`repokit`**: Automates GitHub repository governance, branch protection rulesets, squash merge enforcement, and semantic PR checks.
- **`riced-linux` & `server-setup`**: Manages multi-distro desktop OS packages (Kubuntu LTS / Bazzite Desktop), KDE Plasma 6 configurations, shared dotfiles, and headless Ubuntu Server LTS provisioning.
- **`agentkit`**: Audits and synchronizes agent harness settings, command permissions, model profiles, and developer directives across machines.
