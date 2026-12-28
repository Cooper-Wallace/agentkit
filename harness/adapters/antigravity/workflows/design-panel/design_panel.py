"""Thin Antigravity run_workflow adapter for the portable multi-model design review panel.

Loads canonical role rubrics (harness/roles/*.md), the strict JSON verdict schema
(project/skills/design-review-panel/schemas/panel-verdict.schema.json), and the
shared consensus engine (project/tools/design_panel_consensus.py), resolving diverse
models dynamically via `agentkit quota resolve-panel --json`.
"""

import json
import os
import subprocess
import sys
from pathlib import Path


def _find_agentkit_root() -> Path:
    here = Path(__file__).resolve()
    for parent in here.parents:
        if (parent / "project" / "tools" / "design_panel_consensus.py").is_file():
            return parent
    fallback = Path.home() / "Projects" / "agentkit"
    if (fallback / "project" / "tools" / "design_panel_consensus.py").is_file():
        return fallback
    raise FileNotFoundError("Could not locate agentkit root containing project/tools/design_panel_consensus.py")


AGENTKIT_ROOT = _find_agentkit_root()
sys.path.insert(0, str(AGENTKIT_ROOT / "project" / "tools"))

import design_panel_consensus as consensus  # noqa: E402

SCHEMA_PATH = AGENTKIT_ROOT / "project" / "skills" / "design-review-panel" / "schemas" / "panel-verdict.schema.json"
VERDICT_SCHEMA = json.loads(SCHEMA_PATH.read_text(encoding="utf-8"))

SEAT_TO_ROLE_FILE = {
    "architect": "architect-reviewer.md",
    "adversarial-critic": "adversarial-critic.md",
    "pragmatist": "pragmatist-reviewer.md",
}


def _resolve_panel_seats(harness: str, seats: list[str] | None) -> dict:
    cmd = ["agentkit", "quota", "resolve-panel", "--harness", harness, "--json"]
    if seats:
        cmd.extend(["--seats", ",".join(seats)])
    proc = subprocess.run(cmd, capture_output=True, text=True, check=False)
    if proc.returncode != 0:
        raise RuntimeError(f"agentkit quota resolve-panel failed ({proc.returncode}): {proc.stderr.strip()}")
    return json.loads(proc.stdout)


def _load_role_rubric(seat_name: str) -> str:
    role_file = SEAT_TO_ROLE_FILE.get(seat_name)
    if role_file:
        path = AGENTKIT_ROOT / "harness" / "roles" / role_file
        if path.is_file():
            return path.read_text(encoding="utf-8").strip()
    return f"You are the {seat_name} reviewer on an independent design review panel."


def _read_proposal(proposal_path_str: str) -> str:
    p = Path(proposal_path_str).expanduser()
    if not p.is_absolute():
        p = Path.cwd() / p
    if not p.is_file():
        raise FileNotFoundError(f"Proposal file not found: {p}")
    return p.read_text(encoding="utf-8")


async def _run_panel(scope):
    proposal_path = args["proposal_path"]
    proposal_title = args.get("proposal_title") or Path(proposal_path).name
    context_summary = args.get("context_summary", "").strip()
    harness = args.get("harness", "antigravity-app")
    requested_seats = args.get("seats") or None
    output_path = args.get("output_path", "").strip()

    phase("Pre-Flight: Quota & Seat Resolution")
    proposal_text = _read_proposal(proposal_path)
    resolution = _resolve_panel_seats(harness, requested_seats)
    if resolution.get("wrapup_needed"):
        raise RuntimeError("Quota wrap-up needed across all groups; aborting multi-model panel.")

    seats = resolution["seats"]
    log(
        f"Resolved {len(seats)} panel seat(s) for harness={resolution['harness']} "
        f"(diversity_met={resolution['diversity_met']}, families={resolution['distinct_families']})"
    )

    reviewers = {}
    for s in seats:
        seat_name = s["seat"]
        rubric = _load_role_rubric(seat_name)
        model_alias = s.get("subagent_alias") or "inherit"
        if model_alias not in ("inherit", "flash_lite", "flash", "pro"):
            model_alias = "inherit"
        reviewers[seat_name] = agent(
            prompt=(
                f"{rubric}\n\n"
                "Operate strictly read-only. Do not edit files. "
                "Return your review via `finish` conforming strictly to the provided JSON schema."
            ),
            schema=VERDICT_SCHEMA,
            role=f"Panel: {seat_name} ({s.get('model', model_alias)})",
            workspace="inherit",
            model=model_alias,
        )

    phase("Round 1: Blind Independent Review")
    r1_prompt = (
        f"# Design Proposal: {proposal_title}\n\n"
        + (f"## Context\n{context_summary}\n\n" if context_summary else "")
        + f"## Proposal Content\n\n{proposal_text}\n\n"
        + "Review this proposal independently from your seat's rubric and call `finish` with your structured verdict."
    )
    seat_order = [s["seat"] for s in seats]
    r1_results = await parallel(seat_order, lambda seat_name: reviewers[seat_name](r1_prompt))
    round1_verdicts = dict(zip(seat_order, r1_results))

    r1_eval = consensus.evaluate_consensus(round1_verdicts)
    log(f"Round 1 status: {r1_eval['status']} (counts={r1_eval['verdict_counts']})")

    round2_verdicts = None
    if r1_eval["needs_round_2"]:
        phase("Round 2: Anonymized Cross-Examination")
        r2_results = await parallel(
            seat_order,
            lambda seat_name: reviewers[seat_name](
                consensus.build_round2_brief(seat_name, round1_verdicts)
            ),
        )
        round2_verdicts = dict(zip(seat_order, r2_results))
        r2_eval = consensus.evaluate_consensus(round2_verdicts)
        log(f"Round 2 status: {r2_eval['status']} (counts={r2_eval['verdict_counts']})")

    phase("Synthesis")
    tok = tokens_used(scope)
    report_md = consensus.render_review_markdown(
        proposal_title=proposal_title,
        panel_resolution=resolution,
        round1_verdicts=round1_verdicts,
        round2_verdicts=round2_verdicts,
        tokens_summary=tok,
    )

    if output_path:
        out_file = Path(output_path).expanduser()
        out_file.parent.mkdir(parents=True, exist_ok=True)
        out_file.write_text(report_md, encoding="utf-8")
        log(f"Wrote design review report to {out_file}")

    log(f"Panel complete. Total tokens used: {tok.get('total_tokens', 0)}")
    return report_md


max_tokens = int(args.get("max_tokens", 300000))
max_seconds = int(args.get("max_seconds", 300))
max_agents = max(len(args.get("seats") or [1, 2, 3]) + 1, 4)

try:
    final_report = await with_budget(
        _run_panel,
        max_tokens=max_tokens,
        max_agents=max_agents,
        max_seconds=max_seconds,
    )
    print(final_report)
except BudgetExceeded as exc:
    log(f"Design panel halted by budget guardrail: {exc}")
    raise
