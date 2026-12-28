# Autonomous Orchestrator Plugin Directives

These runtime directives govern the hook behaviors and environment overrides of the `autonomous-orchestrator` plugin. Core cognitive model tiering, subagent complexity routing, AgentVault memory, and git hygiene rules are defined in root workspace directives (`AGENTS.md`).

---

## 1. Lifecycle Hook Behaviors & Environment Overrides

- **`SessionStart` Compliance Guard (`scripts/guard-agentkit-compliance.sh`)**:
  - Automatically audits Antigravity harness settings against agentkit declarative standards on session start.
  - Set `AGENTKIT_AUTO_APPLY=1` to auto-heal discrepancies via `agentkit apply`.
  - Set `AGENTKIT_SKIP_SESSION_AUDIT=1` to bypass session start compliance checks.

- **`PreToolUse` Subagent Delegation Gate (`scripts/guard-subagent-delegation.sh`)**:
  - Enforces subagent delegation for project file edits (`edit_file`, `write_file`).
  - Controlled via `AGENTKIT_DELEGATION_POLICY`:
    - `balanced` (default): blocks standalone frontier root orchestrators (`Gemini Carbon`, `Gemini Argon`, `Claude Opus 5.5`, `Claude Sonnet 5.5`) outside a post-`exit_plan_mode` execution phase while allowing worker/fast execution models, subagents, and swarm workers.
    - `strict`: model-agnostic subagent-first enforcement — blocks ALL standalone root sessions (regardless of model family) from editing project files directly, allowing only subagents, swarm workers, and post-`exit_plan_mode` turns.
    - `off`: disables delegation enforcement (equivalent to `AGY_ALLOW_ROOT_EDIT=1` / `AGENTKIT_ALLOW_ROOT_EDIT=1`).
  - Edits inside Obsidian AgentVault (`$HOME/Documents/AgentVault` or `$HOME/AgentVault`), `~/.gemini/`, and session brain directories are always permitted.

- **`PreToolUse` Headroom Token Compression (`agentkit hook filter-and-wrap` & `agentkit hook headroom-wrap`)**:
  - Compresses command outputs >= 1,500 chars by 60–90% to conserve context window tokens.
  - Full uncompressed outputs are cached for Reversible CCR retrieval at `~/.cache/antigravity-headroom/<hash>.txt`.
  - Set `AGY_DISABLE_TOKEN_COMPRESSION=1` to bypass output compression.

- **`Stop` Quality Gate (`scripts/verify-clean-completion.sh`)**:
  - Prevents session completion if git working tree contains uncommitted modifications or if unit tests fail.
  - Swarm- & async-aware: yields cleanly when `fullyIdle` is `false` so Swarm Coordinators and parent threads are never blocked while background subagents or workers are still running.
  - Read-only conversational turns (no mutating tools invoked since last user prompt) stop cleanly without triggering test suites.
  - Set `AGY_ALLOW_DIRTY_STOP=1` to bypass dirty worktree and test verification gates.
