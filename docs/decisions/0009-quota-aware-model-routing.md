# ADR 0009: Quota-Aware Model Routing, Subagent Complexity Tiers, and Graceful Wrap-Up Protocol

## Context

Autonomous multi-model workflows under `agentkit` coordinate high-tier root orchestrators with concurrent subagents across short-lived feature branches. However, production operations across developer workstations revealed four operational failure modes under heavy development loads:

1. **Catastrophic Quota Exhaustion & Hung Subagents**:
   - Subagents dispatched during long-running feature DAGs or large fan-outs previously had zero runtime awareness of remaining token quotas.
   - When a quota family (such as Google Gemini daily/weekly allocations) exhausted mid-execution, subagent invocations stalled or failed abruptly. Parent orchestrators hung waiting for responses that would never arrive, leaving uncommitted changes and unmerged worktrees.
2. **Retirement of Gemini 3.1 Pro / 3.0 Pro from Antigravity CLI**:
   - Google Antigravity CLI retired Gemini 3.1 Pro and 3.0 Pro endpoints. Previous model profiles (e.g. `pro-flash`) and references to `Gemini 3.0 Pro` as a root orchestrator or subagent tier became obsolete.
   - Workflows required an updated model tiering strategy reconciling Orchestrator (Carbon), Gemini Carbon, Orchestrator (Argon) (Enterprise), Gemini Argon (Enterprise), Orchestrator (Neon), Gemini Neon (`Low`/`Medium`/`High`/`XHigh`), Gemini Helium (`Low`/`Medium`/`High`/`XHigh`), Gemini Hydrogen (`Low`/`Medium`/`High`/`XHigh`), Claude Opus 5.5, and Claude Sonnet 5.5.
3. **Uniform Subagent Over-Provisioning**:
   - Subagents were uniformly dispatched as `flash` or `inherit` regardless of whether the task was a 3-line doc typo fix or a deep cross-module security refactoring.
   - Simple mechanical tasks (file renames, formatting, regex find-and-replace, single-command checks) unnecessarily consumed standard Flash quota, while complex architectural subtasks lacked an escalation path to deep reasoning models.
4. **Ungraceful Termination on Final Token Depletion**:
   - When token exhaustion occurred near the end of a sprint or daily limit, agents were terminated without capturing state, running final test suites, or documenting unfinished task DAGs for resuming in the next quota window.

---

## Decision

1. **Updated Cognitive Architecture & Model Tiering**:
   - **Retire Gemini 3.1 Pro / 3.0 Pro**: Deprecate `pro-flash` in favor of `flash-high`. Pro endpoints are removed from root default configurations.
   - **Root Orchestrator Hierarchy**:
     - **Primary Tier (`carbon-flash` [default] / `argon-flash`)**: Orchestrator (Carbon) (`gemini-pro-orchestrator`) and Gemini Carbon (`Medium` default/`High`/`Low`), alongside Orchestrator (Argon) and Gemini Argon (`Low`/`Medium`/`High`; Enterprise tier via Gemini Enterprise / Google Cloud / Gemini Platform API; `Model: "pro"` / `"inherit"`) when Carbon/Argon quota is available AND the task involves complex architecture, multi-repo task DAG generation, two-phase Plan & Execute (`exit_plan_mode`, pairing with `Gemini Helium` default executor or `Gemini Hydrogen` fallback), or adversarial diff auditing.
     - **Standard Tier (`neon-high` / `helium-high` / `hydrogen-high` / `flash-high`)**: Orchestrator (Neon) (`gemini-pro-orchestrator-neon`) and Gemini Neon (`High` default / `XHigh`; profile `neon-high`; default `settings.default.json` model `Gemini Neon (High)`), Gemini Helium (`High` default / `XHigh`; profile `helium-high`; fast high-efficiency execution & parallel subagent model), and Gemini Hydrogen (`High` / `XHigh`; profile `hydrogen-high`) for standard feature and lifecycle workflows (`flash-high` is retained as a legacy compatibility profile after the retirement of Gemini 3.8 Flash).
     - **Fallback Tiers (`opus-flash` / `sonnet-flash`)**: Claude Opus 5.5 or Claude Sonnet 5.5 (`Model: "opus"` / `"inherit"`) when Gemini quota groups are exhausted or rate-limited.
   - **Subagent Complexity Tiers**:
     - `low`: `flash_lite` (file moves/renames, mechanical find-replace, formatting, doc typos, simple one-command inspection).
     - `med`: `flash` (feature code, tests, localized refactors).
     - `high`: `flash` (cross-module refactors, complex debugging, security), with escalation to `pro` (Gemini Carbon / Gemini Argon) for architecture, multi-repo design, or adversarial review when Carbon/Argon quota is healthy.
     - Subagents support both built-in abstract tiers (`flash_lite`, `flash`, `pro`, `inherit`) and direct enabled Gemini model selections (e.g. `Gemini Helium (High)`, `Gemini Neon (High)`) on personal Google accounts.
     - **Tag Convention**: Orchestrators must place `[complexity: low|med|high]` at the start of subagent prompts.

2. **Language Server Quota Summary Polling**:
   - Interface deterministically with the Antigravity Language Server RPC endpoint `RetrieveUserQuotaSummary` (`http://$ANTIGRAVITY_LS_ADDRESS/exa.language_server_pb.LanguageServerService/RetrieveUserQuotaSummary` using header `x-codeium-csrf-token: $ANTIGRAVITY_CSRF_TOKEN`).
   - Group quotas into 3 canonical operational families (with automatic mirroring from `gemini` into `argon` when live Antigravity payloads report only the 2 unified groups `Gemini Models` and `Claude and GPT models`):
     - **Gemini Family (`gemini`)**: Orchestrator (Neon), Gemini Neon (`Low`/`Medium`/`High`/`XHigh`), Gemini Helium (`Low`/`Medium`/`High`/`XHigh`), Gemini Hydrogen (`Low`/`Medium`/`High`/`XHigh`), and Flash/Lite tiers.
     - **Claude + GPT Family (`claude`)**: Claude Opus 5.5, Claude Sonnet 5.5, and GPT-OSS 120B.
     - **Gemini Carbon / Argon Family (`argon` canonical group ID)**: Orchestrator (Carbon), Gemini Carbon (`Low`/`Medium`/`High`), Orchestrator (Argon), and Gemini Argon (`Low`/`Medium`/`High`, Enterprise tier) dedicated deep reasoning quota.
   - Cache responses locally (`~/.cache/antigravity-quota/summary.json` or configurable via `AGENTKIT_QUOTA_CACHE`) with a 60-second TTL (`cache_ttl_seconds: 60`) to avoid RPC overhead during parallel subagent fan-outs.
   - Provide testing fixtures and emergency overrides via `AGENTKIT_QUOTA_FIXTURE` and `AGENTKIT_QUOTA_GUARD=0`.

3. **Autonomous Quota Guardian Plugin (`quota-guardian`)**:
   - Introduce `harness/plugins/quota-guardian/` equipped with a `PreToolUse` hook intercepting `invoke_subagent` calls (`scripts/guard-quota.py`).
   - **Automated Fallback Rerouting (`switch_threshold: 0.15`)**: When a target model's quota group falls below 15% remaining capacity, the hook automatically inspects `config/quota.json` fallback chains and mutates the `Model` argument in-flight to route the subagent to an available healthy model family without interrupting execution.
   - **Complexity-Aware Routing**: Evaluates `[complexity: low|med|high]` prompt tags to map tasks to `flash_lite`, `flash`, or `pro` according to live quota headroom.

4. **Graceful Wrap-Up Circuit Breaker (`wrapup_threshold: 0.05`)**:
   - When all eligible quota groups fall below 5% remaining capacity, `guard-quota.py` denies further subagent delegation with a `QUOTA WRAP-UP:` decision.
   - Enforces the `quota-wrapup` protocol:
     - Immediately cease spawning new subagents.
     - Run existing test suites locally to verify current stability.
     - Create a clean WIP commit on the active feature branch (`git commit -m "chore(wip): save state prior to quota wrap-up"`).
     - Generate a structured `handoff.md` detailing completed work, in-flight DAG tasks, and exact commands to resume.
     - Inform the user of the exact reset timestamp and recommend an advisory root model switch.

5. **Advisory Root Model Switching**:
   - Because the root session model cannot be altered programmatically via API during an active session, root switching remains advisory.
   - When root quota is depleted, the agent explicitly instructs the user to switch the session model using the UI model picker dropdown or the `/model` slash command.

6. **CLI Quota Diagnostics**:
   - Provide first-class CLI commands via `agentkit quota`:
     - `agentkit quota status [--json]`: Displays formatted table of remaining percentages, request counts, and reset times across all 3 quota groups.
     - `agentkit quota route --complexity <low|med|high> [--json]`: Recommends optimal model allocation based on real-time quota telemetry.

---

## Consequences

- **Positive (Zero Hung Subagents)**: Proactive pre-tool checks and automated fallback rerouting prevent subagents from failing silently or stalling orchestrator loops when quotas lapse.
- **Positive (Resource Efficiency)**: Complexity tiering routes mechanical and lightweight tasks to `flash_lite`, conserving Flash and Carbon/Argon quotas for heavy engineering tasks.
- **Positive (Predictable Session Handoffs)**: The 5% wrap-up threshold ensures that work is never lost, guaranteeing clean git commits, passing tests, and actionable handoff markdown before complete shutdown.
- **Positive (Modernized Model Profiles)**: Replaces retired Gemini 3.0/3.1 Pro references with `flash-high` (and subsequently `helium-high`/`hydrogen-high`), aligning with current Antigravity CLI capabilities.
- **Tradeoff**: Fallback routing across model providers (e.g. Gemini to Claude) may slightly alter token generation characteristics or output phrasing during high-load periods.

---

## Update (Dec 2026): Gemini Helium & Unified Quota Alignment

- **Display Name Normalization & Gemini Helium**: Live `agy models` display names dropped the `"4"` prefix (`Gemini Neon`, `Gemini Carbon`, `Gemini Hydrogen`, `Gemini Argon`) and introduced **Gemini Helium** (Dec 18, 2026; `helium-high`) as the default Orchestrator executor and high-efficiency parallel subagent model (>40% fewer output tokens than Hydrogen at High).
- **Retirements & Tier Clarification**: `Gemini 3.8 Flash` was retired from the Antigravity picker (`flash-high` retained as a legacy compatibility profile), and `Gemini Argon` is explicitly documented as Enterprise tier (Gemini Enterprise / Google Cloud / Gemini Platform API).
- **Unified Quota Group Mirroring**: When live Antigravity payloads report 2 unified groups (`Gemini Models` and `Claude and GPT models`), `agentkit` mirrors `gemini` quota into the canonical `argon` group ID so fallback and wrap-up gates remain accurate.
