# ADR 0017: Agent-Native Task Tracker (`agentkit task`) with GitHub Issues & AgentVault Integration

## Status

Accepted

## Date

2026-12-29

---

## Context

Autonomous multi-agent engineering workflows across Cooper Wallace's workstation stack previously faced a structural gap between macro operational tracking (**GitHub Issues & Projects**, `contracts.md` §7) and durable knowledge persistence (**Obsidian AgentVault**, [ADR 0010](0010-obsidian-perpetual-knowledge-vault.md)):

1. **Markdown Checklist Contention & Context Amnesia**:
   - Prose task lists in `Projects/<repo>.md` and ephemeral `plan.md` artifacts do not provide machine-queryable dependency graphs, collision-free task IDs, atomic worktree claiming, or structured resumption after context compaction or `quota-wrapup` circuit breakers.
2. **Incompatibility of Upstream Beads (`bd`) with Workstation Invariants**:
   - While Steve Yegge's **Beads (`bd`)** validated the value of hash-addressed, dependency-aware agent issue graphs (`bd ready --json`, `--claim`, compaction), upstream `bd` relies on a Dolt SQL server/daemon and stores mutable state in repo-local `.beads/` directories.
   - Storing mutable tracker state inside code repositories causes `.beads/dolt-access.lock` contention across concurrent Git worktrees, dirties atomic subagent commits ([ADR 0011](0011-git-tree-management-and-worktree-isolation.md)), introduces external runtime bloat, and duplicates Obsidian AgentVault.
3. **Unused `agentkit dag` Stub**:
   - The Go migration (PR #8) introduced a minimal `agentkit dag` (`plan`/`status`/`run`) stub persisting `.agentkit/dag_checkpoint.json` inside code repositories, with SQL string helpers unused by any database driver and no CRUD, claiming, GitHub sync, or AgentVault integration.

---

## Decision

We retire the `agentkit dag` stub completely (with no deprecated CLI alias) and introduce **`agentkit task`**, a pure Go 1.23+ standard-library (`CGO_ENABLED=0`) agent-native task graph engine implementing a **3-plane architecture**:

### 1. Three-Plane Role Separation
- **Macro Operational Plane — GitHub Issues & Projects**:
  - Remains the authority for user-visible bugs, feature deliverables, epics, automated `repokit` governance incidents, PR linking (`Closes #N`), and cross-repo sprint boards.
  - Ephemeral subagent micro-tasks are never pushed to GitHub Issues unless explicitly promoted (`agentkit task promote <id>`).
- **Meso Execution Plane — `agentkit task` (`cli/internal/task`)**:
  - Owns collision-free hash IDs (`ak-<hex>`), dependency edges (`depends_on`) with Kahn topological sort and cycle rejection, deterministic ready-queue queries (`ready --json`), atomic worker claiming (`claim`), first-class agent metadata (`complexity`, disjoint `files` globs, `ac_ids`, `knowledge_links`, `branch`, `commit_sha`, `pr_url`), and closed-task compaction.
  - Stored **outside** code repositories inside Obsidian AgentVault at `AgentVault/Tasks/<project>.jsonl` (with compacted history in `AgentVault/Tasks/archive/<project>.jsonl`), keeping code repository working trees 100% clean across concurrent worktrees.
- **Durable Knowledge Plane — Obsidian AgentVault**:
  - Retains sole ownership of ADRs, architecture contracts, session handoffs, visual `.canvas` diagrams, offline directives (`User-Input/pending/`), and human-authored project prose (`Projects/<project>.md`).
  - Receives strictly **one-way generated Markdown projections** (`AgentVault/Tasks/<project>.md` and `AgentVault/Tasks/Index.md`) embedded into `Projects/<project>.md` via Obsidian transclusion (`![[Tasks/<project>]]`) so `agentkit` never mutates hand-written project prose.
  - Supports on-demand open JSON Canvas generation (`agentkit task canvas`).

### 2. Concurrency, Storage & Cross-Platform Safety
- **Per-Project Deterministically Sorted JSONL**: One compact JSON object per line sorted by `(created_at, id)` so `AgentVault` Git diffs stay clean and human-readable across workstations.
- **Cross-Process Locking & Atomic Writes**: Build-tagged locking (`syscall.Flock` on Unix, exclusive lockfile on Windows) paired with temp-file + `fsync` + atomic `os.Rename`. Ephemeral lock and sync-TTL metadata files (`Tasks/.*.lock`, `Tasks/.*.sync.json`) are excluded via `AgentVault/.gitignore`.

### 3. GitHub Issue Synchronization & Field Ownership
- **Pull-by-Default via `gh` CLI**: `agentkit task sync` fetches GitHub issues using `gh issue list` with strict per-field ownership—GitHub owns `title`, `state`, `labels`, and `url` on linked epics, while local `agentkit task` retains `depends_on`, `files`, `complexity`, `ac_ids`, `knowledge_links`, `claimed_by`, and all local subtasks.
- **Explicit Writes Only**: Writing to GitHub requires explicit `--push` (creating or updating a single idempotent `<!-- agentkit-task-progress -->` comment on linked parent issues) or `agentkit task promote <id>` (creating a new GitHub issue). Both honor `--dry-run`. Closing GitHub issues remains bound to PR merge (`Closes #N`) under human-only trunk promotion.
- **Safe Offline Degradation**: Missing `gh`, unauthenticated environments, or offline networks degrade cleanly (`status: "offline_skipped"`) without disrupting local task operations.

### 4. Lifecycle Hook Integration (Decoupled from `agentkit caffeine`)
- **`SessionStart` (`agentkit hook task-session-sync`)**:
  - Registered as a separate, independently toggleable hook entry (`task-session-sync`) in `harness/plugins/autonomous-orchestrator/hooks.json` alongside `agentkit-compliance-guard`.
  - Completely decoupled from `agentkit caffeine`.
  - Skips subagents, non-Git workspaces, and `AgentVault` itself.
  - Uses stale-while-revalidate with a `5m` per-repo TTL (`AGENTKIT_TASK_SYNC_TTL`) and non-blocking lock: spawns a detached background `agentkit task sync --quiet --background` (`Setsid` + `/dev/null` FDs) so startup latency stays negligible, falling back to a **bounded inline sync (`<= 2s` timeout)** when detached spawning fails or `AGENTKIT_TASK_SYNC_MODE=inline` is set.
  - Never auto-commits or pushes `AgentVault` from background hooks.
- **`PreToolUse` (`agentkit hook guard-task-files`)**:
  - Registered as a separate hook entry (`task-file-guard`) matching `invoke_subagent|swarm` (`action == "add"` only for `swarm`).
  - Inspects active `claimed` tasks in the current workspace's `AgentVault/Tasks/<project>.jsonl` to detect overlapping `--files` paths/globs across concurrent workers.
  - Emits an **advisory warning by default** (`decision: "allow"` with warning `reason`), upgrading to **hard `deny`** when `AGENTKIT_TASK_STRICT_FILES=1` is set.

---

## Consequences

### Positive
- **Zero Repo Pollution & Worktree Safety**: Concurrent subagents can claim, update, and close DAG nodes without ever touching `.git` inside code repositories.
- **Deterministic Session Resumption**: Post-compaction and post-`quota-wrapup` sessions immediately query `agentkit task ready --json` instead of parsing prose handoffs.
- **Unified Macro/Meso/Knowledge Experience**: GitHub Issues flow automatically into the local agent queue, while Obsidian displays live task state inline via `![[Tasks/<project>]]` without risking clobbered documentation.
- **Zero External Dependencies**: Compiles into the single static `CGO_ENABLED=0` `agentkit` binary across Linux, macOS, and Windows.

### Trade-offs & Mitigations
- **Breaking Removal of `agentkit dag`**: Any scripts calling the legacy `agentkit dag` stub must migrate to `agentkit task` (`task graph`, `task ready`, `task add`). Impact is minimal because `dag` was unused outside unit tests.
- **One-Way Markdown Projection**: Manual edits inside generated `Tasks/<project>.md` files will be overwritten on the next mutation. Mitigated by clear auto-generated callout headers and preserving `User-Input/pending/` for offline human input.
