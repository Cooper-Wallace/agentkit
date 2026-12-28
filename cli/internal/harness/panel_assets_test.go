package harness

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestDesignPanelAssetsAndConsensusEngine(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}

	// 1. Validate panel-verdict.schema.json and workflow.json parse cleanly
	for _, rel := range []string{
		"project/skills/design-review-panel/schemas/panel-verdict.schema.json",
		"harness/adapters/antigravity/workflows/design-panel/workflow.json",
	} {
		full := filepath.Join(repoRoot, rel)
		raw, err := os.ReadFile(full)
		if err != nil {
			t.Fatalf("missing asset %s: %v", full, err)
		}
		var js map[string]any
		if err := json.Unmarshal(raw, &js); err != nil {
			t.Fatalf("invalid JSON in %s: %v", full, err)
		}
	}

	// 2. Verify SKILL.md and ADR 0016 exist
	for _, rel := range []string{
		"project/skills/design-review-panel/SKILL.md",
		"docs/decisions/0016-portable-multi-agent-governance-and-harness-adapters.md",
	} {
		full := filepath.Join(repoRoot, rel)
		if _, err := os.Stat(full); err != nil {
			t.Fatalf("missing doc/skill %s: %v", full, err)
		}
	}

	// 3. Validate Python syntax (including top-level await in design_panel.py) & run consensus engine unit tests
	pythonBin, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available on PATH")
	}

	pyTest := `
import ast
import json
import sys
from pathlib import Path

repo = Path(sys.argv[1])

# A. Syntax-check both Python files (allowing top-level await for run_workflow script)
for rel, allow_tla in [
    ("project/tools/design_panel_consensus.py", False),
    ("harness/adapters/antigravity/workflows/design-panel/design_panel.py", True),
]:
    p = repo / rel
    src = p.read_text(encoding="utf-8")
    flags = ast.PyCF_ALLOW_TOP_LEVEL_AWAIT if allow_tla else 0
    compile(src, str(p), "exec", flags=flags)

# B. Exercise consensus engine happy paths and guarded failures
sys.path.insert(0, str(repo / "project" / "tools"))
import design_panel_consensus as c

def make_verdict(verdict="approve", blockers=None):
    return {
        "verdict": verdict,
        "confidence": 0.9,
        "summary": "Looks solid overall.",
        "blocking_issues": blockers or [],
        "non_blocking_suggestions": ["Consider minor doc polish."],
        "tradeoffs": ["Slightly more indirection for cleaner harness seam."],
        "open_questions": [],
    }

# 1. Unanimous Round 1 approval -> no Round 2 needed
r1_ok = {
    "architect": make_verdict("approve"),
    "adversarial-critic": make_verdict("approve"),
    "pragmatist": make_verdict("approve"),
}
eval_ok = c.evaluate_consensus(r1_ok)
assert eval_ok["status"] == "CONSENSUS_APPROVED", eval_ok
assert eval_ok["needs_round_2"] is False, eval_ok

# 2. Blocking critical issue -> requires Round 2 & anonymizes peer identities
r1_block = {
    "architect": make_verdict("approve"),
    "adversarial-critic": make_verdict("block", [{
        "id": "SEC-1",
        "severity": "critical",
        "area": "permissions",
        "rationale": "Malformed JSON could be overwritten.",
        "concrete_fix": "Refuse write on json parse error.",
    }]),
    "pragmatist": make_verdict("approve_with_changes"),
}
eval_block = c.evaluate_consensus(r1_block)
assert eval_block["status"] == "REQUIRES_CROSS_EXAMINATION", eval_block
assert eval_block["needs_round_2"] is True, eval_block

brief = c.build_round2_brief("architect", r1_block)
assert "Reviewer A" in brief and "Reviewer B" in brief, brief
assert "adversarial-critic" not in brief and "pragmatist" not in brief, brief
assert "SEC-1" in brief, brief

# 3. Round 2 still blocked -> final Markdown escalates to REQUIRES_HUMAN_ARBITRATION
panel_res = {
    "harness": "antigravity-app",
    "diversity_met": True,
    "distinct_families": ["argon", "claude", "gemini"],
    "seats": [
        {"seat": "architect", "model": "Gemini Carbon (High)", "family": "argon"},
        {"seat": "adversarial-critic", "model": "Claude Opus 5.5", "family": "claude"},
        {"seat": "pragmatist", "model": "Gemini Helium (High)", "family": "gemini"},
    ],
}
md = c.render_review_markdown("PR3 Architecture", panel_res, r1_block, r1_block, {"total_tokens": 12345})
assert "REQUIRES_HUMAN_ARBITRATION" in md, md
assert "SEC-1" in md and "12345" in md, md

# 4. Guarded failure: empty verdicts rejected
try:
    c.evaluate_consensus({})
    raise AssertionError("expected ValueError on empty verdicts")
except ValueError:
    pass

# 5. Guarded failure: invalid verdict enum & out-of-range confidence rejected
bad = make_verdict("ship_it")
bad["confidence"] = 1.5
errs = c.validate_verdict(bad, seat="architect")
assert len(errs) >= 2, errs

print("python design panel assertions passed")
`

	cmd := exec.Command(pythonBin, "-c", pyTest, repoRoot)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("python design panel validation failed: %v\noutput:\n%s", err, string(out))
	}
}
