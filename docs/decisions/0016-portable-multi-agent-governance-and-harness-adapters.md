# ADR 0016: Portable Multi-Agent Governance, Multi-Model Design Panels, and Harness Adapter Seam

- **Status:** Accepted
- **Date:** 2026-12-28
- **Supersedes / Extends:** [ADR 0007](0007-agentkit-harness-agnostic-standardisation.md), [ADR 0008](0008-harness-project-bifurcation-and-aptitude-consolidation.md)

---

## Context

As daily workstation engineering shifts primarily to the **Google Antigravity App** (rich multi-agent UI, `/swarm`, `run_workflow`, Custom Agents, and `~/.gemini/config/config.json`) while retaining **Antigravity CLI (`agy`)** for SSH/server/headless environments—and keeping space open for alternative harnesses (Claude Code, Codex, OpenCode)—three architectural needs emerged:

1. **Avoid Vendor & Surface Lock-In:** Hardcoding Antigravity-only model names, tool names, or config paths into skills, rubrics, and governance logic would prevent reusing those assets across CLI/App surfaces and future providers.
2. **Standardize High-Velocity Multi-Agent Delivery:** Subagents should be standard practice for multi-file features, `/swarm` should be a governed high-velocity option for complex cross-layer work, and deterministic code-driven fan-out (`run_workflow`) should power repeatable bulk uplifts and consensus reviews—without lifecycle hooks (`Stop`, `PreToolUse`) causing false blocks or quota surprises.
3. **Structured Multi-Model Consensus for Complex Design Reviews:** High-risk architectural, security, or cross-repo decisions benefit from multiple genuinely diverse model families critiquing a proposal blind before implementation, rather than relying on a single model's blind spots.

---

## Decision

We adopt a **Portable Core + Thin Harness Adapters** architecture across `agentkit`:

### 1. Portable Core (Model- & Harness-Agnostic)
- **Canonical Role Registry (`config/roles.json` + `harness/roles/*.md`):** Specialist roles (`code-worker`, `test-verifier`, `codebase-scout`, `architect-reviewer`, `adversarial-critic`, `pragmatist-reviewer`) are declared using abstract cognitive tiers (`fast`, `balanced`, `frontier`, `adversarial`) and plain Markdown briefs with zero vendor model strings.
- **Portable Work-Distribution Playbook (`project/skills/multi-agent-delivery/SKILL.md`):** Defines the 4-tier delivery matrix (Single Thread → Disjoint Subagents → Swarm with independent Verifiers → Deterministic Bulk Fan-Out) plus local vs. headless CLI/SSH vs. remote sandbox guidance.
- **Portable Multi-Model Design Review Protocol (`project/skills/design-review-panel/` + `project/tools/design_panel_consensus.py`):** Defines a strict JSON verdict schema (`panel-verdict.schema.json`), blind Round 1 critique, anonymized Round 2 cross-examination, deterministic consensus evaluation, and human-arbitration report synthesis in zero-dependency Python 3.
- **Harness-Agnostic Panel Seat Resolver (`agentkit quota resolve-panel`):** Resolves abstract panel seats to diverse healthy models per harness (`antigravity`, `antigravity-app`, `antigravity-cli`, `claude-code`, `generic`) using live quota health.

### 2. Thin Harness Adapters
- **Go Harness Adapter Interface (`internal/harness/adapter.go`):** Formalizes the `Adapter` interface and `Registry` (`AntigravityCLIAdapter`, `AntigravityAppAdapter`, and composite `"antigravity"` resolution) so future harnesses (e.g., `claude-code`, `codex`, `opencode`) plug in by registering a single adapter implementation.
- **Antigravity Runtime Hooks & Custom Agents:**
  - `verify-clean-completion.sh` honors `fullyIdle=false` so Swarm Coordinators and async parents yield cleanly while background workers run.
  - `guard-subagent-delegation.sh` supports `AGENTKIT_DELEGATION_POLICY=strict|balanced|off` plus swarm worker detection.
  - `quota-guardian` intercepts `invoke_subagent|swarm|run_workflow`, passes non-spawning `swarm` management actions through unconditionally, and maps degraded `swarm` fallbacks to valid display model names.
  - `agentkit apply` renders canonical `harness/roles/*.md` briefs into Antigravity plugin Custom Agents (`autonomous-orchestrator/agents/*.md`) with byte-for-byte drift protection in CI.
- **Thin Antigravity Workflow Runner (`harness/adapters/antigravity/workflows/design-panel/`):** Executes the portable design review panel natively via `run_workflow` (`parallel`, stateful `agent`, `phase`, `with_budget`) while delegating seat selection to `agentkit quota resolve-panel` and consensus synthesis to `design_panel_consensus.py`.

---

## Consequences

- **Positive:** All engineering standards, role rubrics, review schemas, and consensus logic have a single portable source of truth shared identically across Antigravity App, Antigravity CLI, and future harnesses.
- **Positive:** High-velocity `/swarm` and `run_workflow` sessions operate safely under `agentkit`'s quota, git, and completion gates without premature hook friction.
- **Positive:** Adding a new harness adapter requires implementing one Go `harness.Adapter` and adding one tier-binding table entry in `config/roles.json` / `internal/quota/panel.go`.
- **Tradeoff:** Maintaining both canonical role briefs and pre-rendered Antigravity Custom Agents requires the automated drift-guard test (`TestLoadEmbeddedRolesAndSyncDriftGuard`) to keep them synchronized.
