---
name: multi-agent-delivery
description: Harness- and model-agnostic 4-tier work-distribution playbook for choosing between single-thread execution, disjoint parallel subagents, high-velocity agent swarms, and deterministic bulk workflows across local desktop, headless CLI/SSH, and cloud sandboxes.
---

# Multi-Agent Delivery & Work-Distribution Playbook

This skill defines a **model- and harness-agnostic** methodology for distributing engineering work across single agents, parallel subagents, collaborative agent swarms, and deterministic fan-out workflows while preserving git hygiene, guarded-failure test quality, and quota headroom.

---

## 1. The 4-Tier Work-Distribution Matrix

Select the lowest tier that cleanly isolates risk and maximizes velocity:

| Tier | Work Shape | Execution Pattern | Isolation & Verification |
| :--- | :--- | :--- | :--- |
| **Tier 1: Focused Single Thread** | 1–3 tightly coupled files, small bugfixes, quick config/doc updates | Plan → implement → verify in one thread | Active feature branch (`feat/*`, `fix/*`) branched from `origin/main`; single atomic commit |
| **Tier 2: Disjoint Parallel Subagents** *(Standard Default)* | 2–4 clean slices on one feature (e.g., backend package + tests + CLI wiring + docs) | Root orchestrator freezes contracts, then fans out specialist subagents (`code-worker`, `codebase-scout`, `test-verifier`) across strictly disjoint file sets | Isolated git worktrees (`share` / `git worktree add`) per concurrent writer; 1 atomic commit per worker; root integrates & verifies |
| **Tier 3: Swarm / Multi-Agent Team** *(High-Velocity / High-Complexity)* | Cross-module refactors, full-stack features, or ambiguous multi-layer builds requiring dynamic peer coordination | **Contracts-First Phase 0** → Coordinator spawns sharded `code-worker` slice owners + **1 independent `test-verifier` per 2–4 workers** communicating on a shared board | Each editing worker owns an isolated worktree; Verifiers challenge diffs & run `-race`/lint/vet; Coordinator integrates verified commits onto one PR branch |
| **Tier 4: Deterministic Bulk Code Uplift** | Repeatable fan-out over N files, packages, or repos (e.g., adding guarded-failure tests to 15 packages, API migration sweeps, multi-model design panels) | Code-driven orchestration script (`parallel` / `pipeline`) enforcing strict JSON output schemas and hard token/agent/time budgets | Ephemeral isolated branches/worktrees; schema-validated worker outputs aggregated deterministically |

---

## 2. Canonical Specialist Roles (`config/roles.json` + `harness/roles/`)

Always assign clear, non-overlapping responsibilities using the canonical role catalog rather than duplicating boilerplate instructions:

- **`codebase-scout`** *(tier: `fast`, read-only)* — Maps files, symbols, contracts, and test commands before planning.
- **`code-worker`** *(tier: `balanced`, isolated worktree)* — Implements one disjoint file slice with happy-path + guarded-failure tests and produces one atomic Conventional Commit.
- **`test-verifier`** *(tier: `balanced`, test & audit)* — Independently audits diffs, runs full test/lint/race checks, verifies `AC-*` coverage, and reports blocking defects + Known Gaps.
- **Design Review Panel Seats** *(read-only, pre-implementation consensus for complex changes)* — `architect-reviewer` (`frontier`), `adversarial-critic` (`adversarial`, distinct model family), `pragmatist-reviewer` (`balanced`). Run `agentkit quota resolve-panel --harness <name> --json` before convening.

---

## 3. Swarm & High-Velocity Delivery Protocol (Tier 3)

1. **Contracts-First Phase 0 (Sequential):** Land shared interfaces, types, schemas, and boundary checks in one small commit on the feature branch *before* spawning concurrent workers.
2. **Quota Pre-Flight:** Run `agentkit quota status` (and `agentkit quota resolve-panel` if a design review precedes implementation). Respect `<15%` degradation rerouting and `<5%` graceful wrap-up.
3. **Disjoint Ownership & Sharded Briefs:** Every worker brief must name:
   - Exact files/packages owned (strictly disjoint from siblings)
   - Assigned `AC-*` criteria and required guarded-failure test cases
   - Definition of done (exact test/vet command + single atomic Conventional Commit)
4. **Independent Verification Ratio:** Pair every 2–4 `code-worker` instances with an independent `test-verifier` that reviews diffs and executes full-suite verification before integration.
5. **Coordinator-Only Integration & Human-Only Merge:** Workers never push to `main` or merge PRs. The Coordinator cherry-picks/fast-forwards verified worker commits onto the single feature branch, runs final full-suite verification, opens the PR with the commit trail and verification summary, and hands off to the human for manual squash-merge.

---

## 4. Local vs. Headless CLI vs. Remote Sandbox Selection

- **Local Desktop App:** Best for multi-repo work, `AgentVault` memory integration, visual diff/artifact review, Swarm board supervision, and built-in browser verification.
- **Headless CLI (SSH / Remote Servers / CI):** Best when running directly on Linux servers, containers, or low-overhead terminal environments where a GUI is unavailable. Uses the exact same canonical roles, rules, hooks, and `agentkit` commands.
- **Remote / Cloud Sandboxes:** Best for self-contained GitHub-repo uplifts (dependency bumps, test sweeps, doc refreshes, overnight runs) that do not require local toolchains, uncommitted branches, or local `AgentVault` access.

---

## 5. Harness Binding Appendix

| Capability | Antigravity App | Antigravity CLI (`agy`) | Other Harnesses (Claude Code / Codex / Generic) |
| :--- | :--- | :--- | :--- |
| **Tier 2 Subagents** | `invoke_subagent` with `Workspace: "share"` + bundled plugin Custom Agents (`code-worker`, `test-verifier`, `codebase-scout`) | `invoke_subagent` (`Workspace: "share"`) + `agy agentview` triage | Native subagent / task delegation using `harness/roles/*.md` briefs + `git worktree add` |
| **Tier 3 Swarms** | `/swarm` (`workspace: "share"`, `tasks: [...]`) + Overview / Board / Graph UI | `/swarm` TUI board (`Alt+S`) | Multi-agent coordinator / parallel git worktrees |
| **Tier 4 Bulk Uplifts & Panels** | `run_workflow` Python scripts (`parallel`, `pipeline`, `schema`, `with_budget`) | `run_workflow` / `agy -p` scripted fan-out | External Python/SDK runner consuming `config/roles.json` + `agentkit quota resolve-panel --harness generic --json` |
| **Delegation Policy** | `AGENTKIT_DELEGATION_POLICY=strict` or `balanced` | `balanced` (default) or `off` for quick SSH hotfixes | Enforced via workspace `AGENTS.md` + harness hooks |
