---
name: design-review-panel
description: Model- and harness-agnostic multi-model design review protocol using independent blind critique, structured JSON verdicts, anonymized Round 2 cross-examination, and human arbitration tables for complex architectural decisions.
---

# Multi-Model Design Review Panel

Use this skill whenever an engineering proposal, RFC, `plan.md`, or high-risk refactor involves:
- Cross-repository contracts or shared configuration schemas
- Security, sandbox, or permission boundaries
- Persistence/migration changes or concurrency/worktree architecture
- Large multi-agent / `/swarm` fan-outs (>10 files or multiple packages)

The protocol is **model- and harness-agnostic**: canonical reviewer rubrics, the strict JSON verdict schema (`schemas/panel-verdict.schema.json`), and consensus synthesis (`project/tools/design_panel_consensus.py`) work identically across **Antigravity App**, **Antigravity CLI**, and external harnesses.

---

## 1. Canonical Panel Seats

| Seat | Abstract Tier | Diversity Constraint | Primary Lens |
| :--- | :--- | :--- | :--- |
| **`architect`** (`architect-reviewer`) | `frontier` | Primary family | Contracts, invariants, coupling, evolvability, failure modes |
| **`adversarial-critic`** (`adversarial-critic`) | `adversarial` | **`distinct_family`** (cross-family preferred) | Security boundaries, concurrency races, malformed input, rollback safety |
| **`pragmatist`** (`pragmatist-reviewer`) | `balanced` | Healthy available family | KISS/YAGNI, CLI/API ergonomics, testability, delivery velocity |

Resolve concrete models dynamically before convening—never hardcode vendor model strings:

```bash
agentkit quota resolve-panel --harness antigravity --json
```

*(Use `--harness antigravity-app`, `--harness antigravity-cli`, `--harness claude-code`, or `--harness generic` as appropriate.)*

---

## 2. The 2-Round Consensus Protocol

1. **Pre-Flight Quota & Diversity Check**:
   - Run `agentkit quota resolve-panel --harness <name> --json`.
   - If `wrapup_needed == true`, defer the panel and follow `quota-wrapup`.
   - Record `distinct_families` and `diversity_met` transparently in the final report.
2. **Round 1 — Blind Independent Critique**:
   - Launch all 3 panelists **in parallel** in read-only mode on the same proposal/plan/diff.
   - Panelists **must not** see each other's outputs during Round 1 (eliminates anchoring and groupthink).
   - Every panelist must emit a JSON object conforming strictly to `schemas/panel-verdict.schema.json`.
3. **Deterministic Consensus Evaluation**:
   - **Consensus Reached (`CONSENSUS_APPROVED`)**: All panelists return `verdict: "approve"` with zero `critical` or `high` blocking issues. Skip Round 2 and emit the synthesis report.
   - **Dissent or Blockers Detected**: Proceed to Round 2.
4. **Round 2 — Anonymized Cross-Examination (Hard Cap: 1 Round)**:
   - Keep each panelist's Round 1 context (stateful follow-up turn) and share the **anonymized** blocking critiques from the other seats (`Reviewer A`, `Reviewer B`)—never disclosing which model family authored which critique.
   - Ask each panelist to either concede/converge on a revised contract or maintain a reasoned dissent with concrete trade-offs, returning a fresh `panel-verdict.schema.json` object.
   - Never loop past Round 2.
5. **Final Synthesis & Human Arbitration**:
   - Synthesize the consensus outcome (`CONSENSUS_APPROVED`, `CONSENSUS_WITH_CHANGES`, or `REQUIRES_HUMAN_ARBITRATION`), resolved agreements, and an explicit **Unresolved Trade-offs / Human Decision Table** into a Markdown artifact (`design-review.md`), and persist accepted architectural decisions to `docs/decisions/NNNN-*.md` + `AgentVault`.

---

## 3. Running the Panel by Harness

### Antigravity App (Recommended — Native `run_workflow`)
Invoke `run_workflow` with the thin Antigravity adapter script:
- **ScriptPath**: `<agentkit>/harness/adapters/antigravity/workflows/design-panel/design_panel.py`
- **Args**:
  ```json
  {
    "proposal_path": "/abs/path/to/plan.md",
    "context_summary": "Brief scope and constraints",
    "harness": "antigravity-app",
    "output_path": "/abs/path/to/design-review.md",
    "max_tokens": 300000,
    "max_seconds": 300
  }
  ```

### Antigravity CLI (`agy` over SSH / Headless)
- Run `run_workflow` with the same `design_panel.py` script, **or** launch 3 parallel read-only `invoke_subagent` calls using the `subagent_alias` values from `agentkit quota resolve-panel --harness antigravity-cli --json` and aggregate verdicts via `python3 project/tools/design_panel_consensus.py`.

### Other Harnesses (Claude Code / Codex / Direct API)
- Run `agentkit quota resolve-panel --harness <claude-code|generic> --json`, invoke 3 read-only reviewer turns using the canonical rubrics in `harness/roles/{architect-reviewer,adversarial-critic,pragmatist-reviewer}.md` + `schemas/panel-verdict.schema.json`, and synthesize via `project/tools/design_panel_consensus.py`.
