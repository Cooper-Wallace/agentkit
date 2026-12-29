# agentkit - Agent Directives & Architecture

Welcome to the **agentkit** repository. This repository defines, audits, and enforces harness-agnostic AI agent standards, command permissions, cognitive model profiles, quota governance, and developer guidelines across Cooper Wallace's workstations.

---

## 1. Repository Layout

```text
.
├── AGENTS.md                 # Primary canonical agent instructions and repository map
├── GEMINI.md                 # Symlink to AGENTS.md
├── README.md                 # Human-oriented quickstart and usage documentation
├── LICENSE                   # MIT License
├── install.sh                # Builds and installs static binary to ~/.local/bin/agentkit
│
├── cli/
│   ├── cmd/
│   │   └── agentkit/         # Primary Go 1.23+ CLI tool (audit, apply, diff, snapshot, template, profile, quota, hook, caffeine, wake, sleep, vault, task, update)
│   └── internal/             # Core internal Go packages (appconfig, applet, apply, audit, autostart, caffeine, catalog, diff, harness, hook, quota, server, task, template, update, vault)
│
├── applets/                  # Embedded OS-native desktop presentation applets
│   ├── embed.go              # //go:embed packaging for Plasmoid & SwiftUI assets
│   ├── kde-plasma6/          # KDE Plasma 6 Plasmoid (QML + Kirigami)
│   └── macos/                # macOS SwiftUI MenuBarExtra app
│
├── config/
│   ├── permissions.json      # Declarative catalog of pre-approved commands by category
│   ├── mcp.json              # Standard MCP server configurations and environment requirements
│   ├── profiles.json         # Cognitive model tiering profiles (carbon-flash, argon-flash, neon-high, helium-high, hydrogen-high, flash-high, opus-flash, sonnet-flash)
│   ├── quota.json            # Quota thresholds, provider groups, complexity mappings, and fallback chains
│   ├── roles.json            # Portable core multi-agent roles and harness tier bindings
│   └── settings.default.json # Baseline configuration defaults (theme, non-workspace access)
│
├── harness/                  # Harness-level governance, lifecycle hooks, and plugins
│   ├── adapters/             # Harness-specific adapter assets and workflows (e.g. antigravity)
│   ├── plugins/              # Standard harness plugins
│   │   ├── autonomous-orchestrator/ # Multi-model cognitive tiering (Carbon/Neon/Helium/Flash) & Headroom CCR
│   │   │   ├── agents/       # Synced Custom Agent definitions generated from canonical role briefs
│   │   │   ├── hooks.json    # Subagent delegation, Headroom CCR, git safety gates
│   │   │   ├── rules/        # Cognitive tiering & zero-prompt discipline rules
│   │   │   ├── skills/       # 4-phase autonomous feature lifecycle runbook (auto-lifecycle)
│   │   │   └── scripts/      # Shell lifecycle hook scripts (guard-*)
│   │   ├── quota-guardian/   # Quota monitoring, fallback routing, and graceful wrap-up gate (via `agentkit hook guard-quota`)
│   │   │   ├── hooks.json    # PreToolUse invoke_subagent interception
│   │   │   └── plugin.json   # Plugin metadata manifest
│   │   └── wake-lock/        # Sleep inhibition activity hooks (via `agentkit hook notify-wake`)
│   │       └── hooks.json    # PreInvocation/PreToolUse/Stop wake hooks
│   ├── hooks/                # Lifecycle hooks configuration
│   ├── roles/                # Canonical portable role briefs (code-worker, test-verifier, reviewers)
│   ├── rules/                # Universal agent directives (AGENTS.md)
│   └── skills/               # Harness operational skills
│
├── project/                  # Reusable cross-project skills, tools, and scaffolding templates
│   ├── skills/               # Consolidated engineering & ML skills (multi-agent-delivery, design-review-panel, timeseries-ml, feature-engineering, etc.)
│   ├── tools/                # Reusable project utility scripts (including design_panel_consensus.py)
│   └── templates/            # Project scaffolding templates (AGENTS.md, project-GEMINI.md, hooks.json)
│
└── docs/                     # Documentation suite
    ├── permissions-matrix.md # Security classification and rationale for permissions
    ├── gemini-md-guide.md    # Guide on agent cascading rules
    ├── mcp-guide.md          # MCP standardization & decoupled secrets guide
    ├── plugins-and-hooks-guide.md # Guide on lifecycle hooks and plugin architectures
    ├── replication-guide.md  # Multi-machine setup checklist
    ├── settings-reference.md # Complete anatomy of CLI settings
    └── decisions/            # Architecture Decision Records (ADRs)
        ├── 0001-permission-merging-strategy.md
        ├── 0002-dual-naming-convention.md
        ├── 0003-global-vs-workspace-rules.md
        ├── 0004-plugin-and-hook-templating.md
        ├── 0005-declarative-mcp-management-and-env-advisories.md
        ├── 0006-token-compression-and-cross-repo-memory.md
        ├── 0007-agentkit-harness-agnostic-standardisation.md
        ├── 0008-harness-project-bifurcation-and-aptitude-consolidation.md
        ├── 0009-quota-aware-model-routing.md
        ├── 0010-obsidian-perpetual-knowledge-vault.md
        ├── 0011-git-tree-management-and-worktree-isolation.md
        ├── 0012-wake-lock-and-visual-state.md
        ├── 0013-dock-based-caffeine-hud-and-visual-design.md
        ├── 0014-system-tray-caffeine-architecture.md
        ├── 0015-os-native-caffeine-applets.md
        ├── 0016-portable-multi-agent-governance-and-harness-adapters.md
        └── 0017-agent-native-task-tracker.md
```

---

## 2. Guiding Principles for Agent Interactions

1. **Idempotence & Non-Destructive Operations**:
   - The CLI (`agentkit`) must never erase existing custom permissions, active models, or trusted workspaces from configuration files.
   - Modifying operations must create automated, timestamped backups (`settings.json.bak.<timestamp>`).
   - All state-altering subcommands must respect the `--dry-run` flag.

2. **Harness-Agnostic Abstraction**:
   - Operations support `--harness` (default `antigravity`), abstracting settings schemas and permission formats across developer harnesses.
   - Directives canonicalize on `AGENTS.md` with harness-specific symlinks (`GEMINI.md`).

3. **Cognitive Architecture & Model Tiering**:
   - **Root Orchestrator**:
     - **Primary Tier (`carbon-flash` [default] / `argon-flash`)**: **Orchestrator (Carbon)** (`gemini-pro-orchestrator`) and **Gemini Carbon** (`Medium` default / `High` / `Low`), alongside **Orchestrator (Argon)** and **Gemini Argon** (`Low` / `Medium` / `High`; Enterprise tier via Gemini Enterprise / Google Cloud / Gemini Platform API; `Model: "pro"` / `"inherit"`) when Carbon/Argon quota is available AND task involves complex architecture, multi-repo planning, or adversarial diff review. In `Orchestrator (Carbon)` / `Orchestrator (Neon)` two-phase mode, Phase 1 runs in read-only `plan_mode` and hands off via `exit_plan_mode` to Phase 2 (executed in-place on `Gemini Helium` [default executor, >40% fewer output tokens than Hydrogen at High], fallback `Gemini Hydrogen` or `Gemini Neon`, or via parallel subagents).
     - **Standard Tier (`neon-high` / `helium-high` / `hydrogen-high` / `flash-high`)**: **Orchestrator (Neon)** (`gemini-pro-orchestrator-neon`) and **Gemini Neon** (`High` default / `XHigh` / `Medium` / `Low`; profile `neon-high`; default `settings.default.json` model `Gemini Neon (High)`), **Gemini Helium** (`High` default / `XHigh` / `Medium` / `Low`; profile `helium-high`; fast, high-efficiency execution & parallel subagent model), and **Gemini Hydrogen** (`High` / `XHigh` / `Medium` / `Low`; profile `hydrogen-high`; fallback executor) in the Gemini quota group (`flash-high` is retained as a legacy compatibility profile after the retirement of Gemini 3.8 Flash).
     - **Fallback Tiers (`opus-flash` / `sonnet-flash`)**: **Claude Opus 5.5** / **Claude Sonnet 5.5** (`Low` / `Medium` / `High`; `Model: "opus"` / `"inherit"`) when Gemini quota groups are exhausted or rate-limited.
     - When not in a post-`exit_plan_mode` execution phase, the standalone Root Orchestrator (`Gemini Carbon`, `Gemini Argon`, `Claude Opus 5.5`, `Claude Sonnet 5.5`) MUST NEVER directly edit project source code, tests, or UI files (via `edit_file` or `write_file`) — only artifact files in the session brain directory (`plan.md`). All standalone code implementation and test updates MUST be delegated to worker subagents.
   - **Subagent Complexity Tiers**:
     - `low`: `flash_lite` (file moves/renames, mechanical find-replace, formatting, doc typos, simple one-command inspection).
     - `med`: `flash` (feature code, tests, localized refactors).
     - `high`: `flash` (cross-module refactors, complex debugging, security), with escalation to `pro` (Gemini Carbon / Gemini Argon) for architecture, multi-repo design, or adversarial review when Carbon/Argon quota is healthy.
     - Subagents support both built-in abstract tiers (`flash_lite`, `flash`, `pro`, `inherit`) and direct enabled Gemini model selections (e.g., `Gemini Helium (High)`, `Gemini Neon (High)`) on personal Google accounts.
     - Tag convention: place `[complexity: low|med|high]` at the start of subagent prompts.
   - **Disjoint-File Parallel Worker Partitioning**:
     - Partition tasks across concurrent subagents operating on strictly disjoint file sets for race-free parallel execution.

4. **Strict Test Coverage & Guarded Failure Standards**:
   - Any modifications to the permission catalog, parser, merger, profiles, quota logic, hook handlers, or audit engine must be accompanied by updated Go unit tests (`cli/cmd/agentkit/*_test.go`, `cli/internal/**/*_test.go`).
   - **Guarded Failure & Safe Degrade Coverage**: Every feature or bugfix test suite must include at least one guarded failure, validation rejection, or safe degrade-mode test alongside happy-path tests.
   - Run Go tests with `go test -v -race ./...`.

5. **Conventional Commits**:
   - Adhere strictly to Conventional Commits 1.0.0.

6. **Dynamic Paths**:
   - Never hardcode `/home/cooper`. Use `$HOME` in bash and `os.UserHomeDir()` in Go.

7. **Minimally Verbose & Deterministic CLI Design**:
   - Design CLIs across projects to be clean, self-documenting, and minimally verbose without unnecessary abbreviation or cryptic shortening.
   - Because developer tools in this ecosystem are predominantly orchestrated agentically (via AI agent workflows, tool calls, scripts, and CI runners), semantic clarity, predictability, and unambiguous command shapes take precedence over rapid human keystroke shortcuts.
   - Top-level operational shorthands are restricted to explicit, high-frequency state toggles (such as `agentkit wake` and `agentkit sleep` for immediate manual power overrides), while arbitrary contractions (`caff`, `cfg`, `mgr`, `sync-tmp`) are strictly prohibited.

---

## 3. Quota Awareness & Graceful Wrap-Up

- **Pre-Flight Quota Inspection**:
  - Check remaining quota with `agentkit quota status` before launching large subagent fan-outs.
- **The 3 Canonical Quota Groups** (plus unified `Gemini Models` mirroring):
  - **Gemini Group** (`gemini`): `Orchestrator (Neon)`, `Gemini Neon` (`Low` / `Medium` / `High` / `XHigh`), `Gemini Helium` (`Low` / `Medium` / `High` / `XHigh`), `Gemini Hydrogen` (`Low` / `Medium` / `High` / `XHigh`), and Flash/Lite tiers (standard root execution and high-throughput subagent execution).
  - **Claude + GPT Group** (`claude`): `Claude Opus 5.5`, `Claude Sonnet 5.5`, `GPT-OSS 120B` (fallback root orchestrator and cross-family execution).
  - **Gemini Carbon / Argon Group** (`argon` canonical group ID): `Orchestrator (Carbon)`, `Gemini Carbon` (`Low` / `Medium` / `High`), `Orchestrator (Argon)`, `Gemini Argon` (`Low` / `Medium` / `High`, Enterprise tier) — dedicated deep reasoning, two-phase planning, and adversarial critique quota. When live Antigravity payloads report 2 unified groups (`Gemini Models` 5h/weekly shared across Neon/Carbon/Helium/Hydrogen/Orchestrator and `Claude and GPT models` 5h/weekly), `agentkit` mirrors `gemini` quota into `argon`.
- **Automated Fallback Routing**:
  - The `quota-guardian` plugin automatically intercepts subagent delegation via `PreToolUse`.
  - When the target model's quota group drops below **15% remaining capacity**, `quota-guardian` dynamically reroutes subagents to a healthy fallback group without interrupting execution.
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
  - The local Obsidian AgentVault (`$HOME/Documents/AgentVault` or `$HOME/AgentVault`, configurable via `$AGENTKIT_AGENTVAULT_PATH` or `$AGENTKIT_VAULT_PATH`) serves as the long-term, human-in-the-loop memory store across sessions, adhering to the open Obsidian Skills standard and "files over apps" philosophy.
  - **Automatic Workspace Whitelisting**: The AgentVault directory (`$HOME/Documents/AgentVault` or `$HOME/AgentVault`) as well as core repositories (`agentkit` and `repokit` at `$HOME/Projects/agentkit` and `$HOME/Projects/repokit`) are automatically whitelisted in Antigravity's `trustedWorkspaces` via `agentkit apply` and `agentkit vault init` to eliminate file read/write prompts during autonomous workflows and cross-repo introspection.
- **Bifurcated Hybrid Storage Contract**:
  - **Repo-Specific Specifications**: Architecture Decision Records (ADRs) and static technical specifications live directly inside `<repo>/docs/` (`docs/decisions/`) versioned alongside project code.
  - **Cross-Repo System State**: High-level cross-repo architecture maps (`workstation-stack.canvas`), living project boards (`Projects/<repo>.md`), offline input queues (`User-Input/`), and immutable session handoffs (`Sessions/`) live in the Git-backed `AgentVault` repository.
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
