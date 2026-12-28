#!/usr/bin/env python3
"""Portable multi-model design review panel consensus and report synthesizer.

Zero external dependencies (Python 3.8+ standard library only). Reusable across
Antigravity run_workflow scripts, Antigravity CLI, and non-Antigravity runners.
"""

from __future__ import annotations

import json
import sys
from pathlib import Path
from typing import Any, Dict, List, Mapping, Sequence, Tuple

VALID_VERDICTS = {"approve", "approve_with_changes", "block"}
VALID_SEVERITIES = {"critical", "high", "medium"}
BLOCKING_SEVERITIES = {"critical", "high"}


def validate_verdict(verdict_obj: Any, seat: str = "") -> List[str]:
    """Validate a panelist verdict dictionary against panel-verdict.schema.json rules."""
    errors: List[str] = []
    prefix = f"[{seat}] " if seat else ""
    if not isinstance(verdict_obj, Mapping):
        return [f"{prefix}verdict must be a JSON object"]

    verdict = verdict_obj.get("verdict")
    if verdict not in VALID_VERDICTS:
        errors.append(f"{prefix}invalid verdict {verdict!r} (expected one of {sorted(VALID_VERDICTS)})")

    confidence = verdict_obj.get("confidence")
    if isinstance(confidence, bool) or not isinstance(confidence, (int, float)) or not (0.0 <= float(confidence) <= 1.0):
        errors.append(f"{prefix}confidence must be a number in [0.0, 1.0]")

    summary = verdict_obj.get("summary")
    if not isinstance(summary, str) or not summary.strip():
        errors.append(f"{prefix}summary must be a non-empty string")

    blocking = verdict_obj.get("blocking_issues")
    if not isinstance(blocking, list):
        errors.append(f"{prefix}blocking_issues must be a list")
    else:
        for idx, issue in enumerate(blocking):
            if not isinstance(issue, Mapping):
                errors.append(f"{prefix}blocking_issues[{idx}] must be an object")
                continue
            for field in ("id", "area", "rationale", "concrete_fix"):
                val = issue.get(field)
                if not isinstance(val, str) or not val.strip():
                    errors.append(f"{prefix}blocking_issues[{idx}].{field} must be a non-empty string")
            sev = issue.get("severity")
            if sev not in VALID_SEVERITIES:
                errors.append(f"{prefix}blocking_issues[{idx}].severity invalid: {sev!r}")

    for list_field in ("non_blocking_suggestions", "tradeoffs", "open_questions"):
        val = verdict_obj.get(list_field)
        if not isinstance(val, list) or not all(isinstance(x, str) for x in val):
            errors.append(f"{prefix}{list_field} must be a list of strings")

    return errors


def extract_high_severity_blockers(verdict_obj: Mapping[str, Any]) -> List[Dict[str, Any]]:
    """Return critical/high blocking issues from a single panelist verdict."""
    issues = verdict_obj.get("blocking_issues") or []
    return [
        dict(issue)
        for issue in issues
        if isinstance(issue, Mapping) and issue.get("severity") in BLOCKING_SEVERITIES
    ]


def evaluate_consensus(seat_verdicts: Mapping[str, Mapping[str, Any]]) -> Dict[str, Any]:
    """Evaluate consensus across panel seats and decide whether Round 2 is needed."""
    if not seat_verdicts:
        raise ValueError("seat_verdicts must contain at least one panelist verdict")

    validation_errors: List[str] = []
    verdict_counts = {"approve": 0, "approve_with_changes": 0, "block": 0}
    high_blockers: List[Dict[str, Any]] = []
    dissenting_seats: List[str] = []

    for seat in sorted(seat_verdicts.keys()):
        v = seat_verdicts[seat]
        errs = validate_verdict(v, seat=seat)
        validation_errors.extend(errs)
        if errs:
            continue

        verdict_val = v["verdict"]
        verdict_counts[verdict_val] += 1
        seat_blockers = extract_high_severity_blockers(v)
        for issue in seat_blockers:
            tagged = dict(issue)
            tagged["seat"] = seat
            high_blockers.append(tagged)

        if verdict_val == "block" or seat_blockers:
            dissenting_seats.append(seat)

    if validation_errors:
        raise ValueError("invalid panel verdicts: " + "; ".join(validation_errors))

    total = len(seat_verdicts)
    if verdict_counts["approve"] == total and not high_blockers:
        status = "CONSENSUS_APPROVED"
        needs_round_2 = False
    elif verdict_counts["block"] == 0 and not high_blockers:
        status = "CONSENSUS_WITH_CHANGES"
        needs_round_2 = False
    else:
        status = "REQUIRES_CROSS_EXAMINATION"
        needs_round_2 = True

    return {
        "status": status,
        "needs_round_2": needs_round_2,
        "verdict_counts": verdict_counts,
        "high_severity_blockers": high_blockers,
        "dissenting_seats": dissenting_seats,
    }


def build_round2_brief(target_seat: str, round1_verdicts: Mapping[str, Mapping[str, Any]]) -> str:
    """Build an anonymized Round 2 cross-examination prompt for target_seat.

    Peer critiques are anonymized as Reviewer A, Reviewer B, ... so panelists evaluate
    arguments on technical merit rather than anchoring on model identity or seat label.
    """
    peer_seats = [s for s in sorted(round1_verdicts.keys()) if s != target_seat]
    lines = [
        "# Round 2: Anonymized Cross-Examination",
        "",
        "Below are the anonymized Round 1 verdicts and blocking issues from the other panelists.",
        "Evaluate each critique strictly on technical merit. Revise your verdict if convinced,",
        "or maintain a clear reasoned dissent if you disagree. Return a fresh JSON verdict.",
        "",
    ]

    for idx, peer in enumerate(peer_seats):
        label = f"Reviewer {chr(ord('A') + idx)}"
        v = round1_verdicts[peer]
        lines.append(f"## {label} (verdict: `{v.get('verdict')}`, confidence: {v.get('confidence')})")
        lines.append(f"Summary: {v.get('summary', '').strip()}")
        blockers = v.get("blocking_issues") or []
        if blockers:
            lines.append("Blocking Issues:")
            for issue in blockers:
                lines.append(
                    f"- [{issue.get('severity')}] ({issue.get('area')}) {issue.get('id')}: "
                    f"{issue.get('rationale')} | Proposed fix: {issue.get('concrete_fix')}"
                )
        else:
            lines.append("Blocking Issues: None")

        tradeoffs = v.get("tradeoffs") or []
        if tradeoffs:
            lines.append("Trade-offs noted: " + "; ".join(tradeoffs))
        lines.append("")

    return "\n".join(lines).strip() + "\n"


def render_review_markdown(
    proposal_title: str,
    panel_resolution: Mapping[str, Any],
    round1_verdicts: Mapping[str, Mapping[str, Any]],
    round2_verdicts: Mapping[str, Mapping[str, Any]] | None = None,
    tokens_summary: Mapping[str, Any] | None = None,
) -> str:
    """Synthesize a clean Markdown design review report suitable for Artifacts or PR comments."""
    final_verdicts = round2_verdicts if round2_verdicts else round1_verdicts
    final_eval = evaluate_consensus(final_verdicts)

    final_outcome = final_eval["status"]
    if round2_verdicts and final_outcome == "REQUIRES_CROSS_EXAMINATION":
        final_outcome = "REQUIRES_HUMAN_ARBITRATION"

    lines = [
        f"# Multi-Model Design Review: {proposal_title}",
        "",
        f"- **Final Outcome:** `{final_outcome}`",
        f"- **Harness:** `{panel_resolution.get('harness', 'unknown')}`",
        f"- **Model Diversity Met:** `{panel_resolution.get('diversity_met', False)}` "
        f"({', '.join(panel_resolution.get('distinct_families', [])) or 'none'})",
        f"- **Rounds Executed:** `{'2 (with anonymized cross-examination)' if round2_verdicts else '1 (direct consensus)'}`",
    ]
    if tokens_summary:
        lines.append(f"- **Total Tokens Used:** `{tokens_summary.get('total_tokens', 0)}`")
    lines.append("")

    lines.extend([
        "## Panel Seat Summary",
        "",
        "| Seat | Model | Family | Round 1 | Final Verdict | Confidence |",
        "| :--- | :--- | :--- | :--- | :--- | :--- |",
    ])

    seat_meta = {s.get("seat"): s for s in panel_resolution.get("seats", []) if isinstance(s, Mapping)}
    for seat in sorted(final_verdicts.keys()):
        meta = seat_meta.get(seat, {})
        r1v = round1_verdicts.get(seat, {}).get("verdict", "-")
        fv = final_verdicts[seat]
        lines.append(
            f"| `{seat}` | {meta.get('model', 'unknown')} | `{meta.get('family', 'unknown')}` "
            f"| `{r1v}` | `{fv.get('verdict')}` | {fv.get('confidence', 0.0):.2f} |"
        )
    lines.append("")

    blockers = final_eval["high_severity_blockers"]
    if blockers:
        lines.extend([
            "## Unresolved Blocking Issues (Human Arbitration Required)",
            "",
            "| Seat | Severity | Area | Issue ID | Rationale | Concrete Fix |",
            "| :--- | :--- | :--- | :--- | :--- | :--- |",
        ])
        for b in blockers:
            lines.append(
                f"| `{b['seat']}` | `{b['severity']}` | {b['area']} | `{b['id']}` "
                f"| {b['rationale']} | {b['concrete_fix']} |"
            )
        lines.append("")
    else:
        lines.extend([
            "## Blocking Issues",
            "",
            "None — zero unresolved `critical` or `high` blockers remain.",
            "",
        ])

    lines.append("## Seat Summaries & Trade-offs")
    lines.append("")
    for seat in sorted(final_verdicts.keys()):
        fv = final_verdicts[seat]
        lines.append(f"### `{seat}`")
        lines.append(fv.get("summary", "").strip())
        suggestions = fv.get("non_blocking_suggestions") or []
        if suggestions:
            lines.append("")
            lines.append("**Non-blocking suggestions:**")
            for item in suggestions:
                lines.append(f"- {item}")
        tradeoffs = fv.get("tradeoffs") or []
        if tradeoffs:
            lines.append("")
            lines.append("**Trade-offs:**")
            for item in tradeoffs:
                lines.append(f"- {item}")
        questions = fv.get("open_questions") or []
        if questions:
            lines.append("")
            lines.append("**Open questions:**")
            for item in questions:
                lines.append(f"- {item}")
        lines.append("")

    return "\n".join(lines).strip() + "\n"


def main(argv: Sequence[str] | None = None) -> int:
    """CLI helper to validate and synthesize a panel report from a JSON bundle."""
    args = list(sys.argv[1:] if argv is None else argv)
    if len(args) != 1 or args[0] in ("-h", "--help"):
        print("Usage: design_panel_consensus.py <verdicts_bundle.json>")
        return 0 if args and args[0] in ("-h", "--help") else 1

    bundle_path = Path(args[0])
    data = json.loads(bundle_path.read_text(encoding="utf-8"))
    report = render_review_markdown(
        proposal_title=data.get("proposal_title", "Design Proposal"),
        panel_resolution=data.get("panel_resolution", {}),
        round1_verdicts=data.get("round1_verdicts", {}),
        round2_verdicts=data.get("round2_verdicts"),
        tokens_summary=data.get("tokens_summary"),
    )
    print(report)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
