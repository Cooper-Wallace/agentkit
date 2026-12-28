package quota

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolvePanelDiverseHealthy(t *testing.T) {
	tempDir := t.TempDir()
	fixture := filepath.Join(tempDir, "healthy.json")
	content := `{
		"groups": [
			{ "displayName": "Gemini Models", "buckets": [{ "remainingFraction": 0.85, "resetTime": "2026-12-28T20:00:00Z" }] },
			{ "displayName": "Claude and GPT models", "buckets": [{ "remainingFraction": 0.90, "resetTime": "2026-12-30T00:00:00Z" }] },
			{ "displayName": "Gemini Carbon", "buckets": [{ "remainingFraction": 0.75, "resetTime": "2026-12-29T00:00:00Z" }] }
		]
	}`
	if err := os.WriteFile(fixture, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	res, err := ResolvePanel(PanelOptions{
		QuotaFile: fixture,
		Harness:   "antigravity-app",
	})
	if err != nil {
		t.Fatalf("ResolvePanel failed: %v", err)
	}
	if res.Harness != "antigravity-app" {
		t.Errorf("expected harness antigravity-app, got %q", res.Harness)
	}
	if !res.DiversityMet || len(res.DistinctFamilies) < 3 {
		t.Errorf("expected 3 distinct families with diversity met, got %+v", res)
	}
	if res.WrapupNeeded {
		t.Errorf("expected WrapupNeeded=false")
	}
	if len(res.Seats) != 3 {
		t.Fatalf("expected 3 default seats, got %d", len(res.Seats))
	}
	if res.Seats[0].Seat != "architect" || res.Seats[0].Family != "argon" || res.Seats[0].Model != "Gemini Carbon (High)" {
		t.Errorf("unexpected architect seat: %+v", res.Seats[0])
	}
	if res.Seats[1].Seat != "adversarial-critic" || res.Seats[1].Family != "claude" || res.Seats[1].Model != "Claude Opus 5.5" {
		t.Errorf("unexpected adversarial-critic seat: %+v", res.Seats[1])
	}
	if res.Seats[2].Seat != "pragmatist" || res.Seats[2].Family != "gemini" || res.Seats[2].Model != "Gemini Helium (High)" {
		t.Errorf("unexpected pragmatist seat: %+v", res.Seats[2])
	}

	table := FormatPanelTable(res)
	if !strings.Contains(table, "architect") || !strings.Contains(table, "adversarial-critic") || !strings.Contains(table, "diversity_met: true") {
		t.Errorf("unexpected panel table:\n%s", table)
	}
}

func TestResolvePanelDegradedAndCrossHarness(t *testing.T) {
	tempDir := t.TempDir()

	// 1. Degraded Claude -> adversarial-critic falls back to healthy gemini while keeping diversity with argon
	claudeDegraded := filepath.Join(tempDir, "claude_degraded.json")
	_ = os.WriteFile(claudeDegraded, []byte(`{
		"groups": [
			{ "displayName": "Gemini Models", "buckets": [{ "remainingFraction": 0.80 }] },
			{ "displayName": "Claude and GPT models", "buckets": [{ "remainingFraction": 0.04 }] },
			{ "displayName": "Gemini Carbon", "buckets": [{ "remainingFraction": 0.70 }] }
		]
	}`), 0644)

	resDeg, err := ResolvePanel(PanelOptions{
		QuotaFile: claudeDegraded,
		Harness:   "antigravity",
	})
	if err != nil {
		t.Fatalf("ResolvePanel degraded failed: %v", err)
	}
	if resDeg.Seats[1].Family != "gemini" {
		t.Errorf("expected adversarial-critic to fall back to healthy distinct gemini family, got %+v", resDeg.Seats[1])
	}
	if !resDeg.DiversityMet {
		t.Errorf("expected diversity still met via argon + gemini, got %+v", resDeg)
	}

	// 2. All critical -> WrapupNeeded=true and degraded fallback flagged
	allCritical := filepath.Join(tempDir, "all_critical.json")
	_ = os.WriteFile(allCritical, []byte(`{
		"groups": [
			{ "displayName": "Gemini Models", "buckets": [{ "remainingFraction": 0.02 }] },
			{ "displayName": "Claude and GPT models", "buckets": [{ "remainingFraction": 0.01 }] }
		]
	}`), 0644)
	resCrit, err := ResolvePanel(PanelOptions{QuotaFile: allCritical, Harness: "antigravity"})
	if err != nil {
		t.Fatalf("ResolvePanel critical failed: %v", err)
	}
	if !resCrit.WrapupNeeded {
		t.Errorf("expected WrapupNeeded=true when all groups critical")
	}
	if !resCrit.Seats[0].DegradedFallback {
		t.Errorf("expected DegradedFallback=true on critical quota")
	}

	// 3. Harness-agnostic bindings: claude-code and generic
	resClaude, err := ResolvePanel(PanelOptions{QuotaFile: claudeDegraded, Harness: "claude-code", Seats: []string{"architect", "pragmatist"}})
	if err != nil {
		t.Fatalf("ResolvePanel claude-code failed: %v", err)
	}
	if resClaude.Seats[0].Model != "opus" || resClaude.Seats[1].Model != "sonnet" {
		t.Errorf("unexpected claude-code models: %+v", resClaude.Seats)
	}

	resGeneric, err := ResolvePanel(PanelOptions{QuotaFile: claudeDegraded, Harness: "generic"})
	if err != nil {
		t.Fatalf("ResolvePanel generic failed: %v", err)
	}
	if resGeneric.Seats[0].Model != "tier:frontier" || resGeneric.Seats[1].Model != "tier:adversarial" || resGeneric.Seats[2].Model != "tier:balanced" {
		t.Errorf("unexpected generic tier bindings: %+v", resGeneric.Seats)
	}

	// 4. Guarded failures: unknown harness & unknown seat
	if _, err := ResolvePanel(PanelOptions{QuotaFile: claudeDegraded, Harness: "unsupported"}); err == nil {
		t.Errorf("expected error for unsupported harness")
	}
	if _, err := ResolvePanel(PanelOptions{QuotaFile: claudeDegraded, Harness: "antigravity", Seats: []string{"architect", "nonexistent"}}); err == nil {
		t.Errorf("expected error for unknown panel seat")
	}
}
