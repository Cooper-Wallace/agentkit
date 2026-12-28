package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadEmbeddedRolesAndSyncDriftGuard(t *testing.T) {
	rolesCat, err := LoadEmbeddedRoles()
	if err != nil {
		t.Fatalf("LoadEmbeddedRoles failed: %v", err)
	}

	expectedRoles := []string{
		"code-worker",
		"test-verifier",
		"codebase-scout",
		"architect-reviewer",
		"adversarial-critic",
		"pragmatist-reviewer",
	}
	for _, name := range expectedRoles {
		role, ok := rolesCat.Roles[name]
		if !ok {
			t.Fatalf("missing canonical role %q in config/roles.json", name)
		}

		// Verify canonical portable brief exists
		briefPath := filepath.Join("..", "..", "..", role.BriefPath)
		briefBytes, err := os.ReadFile(briefPath)
		if err != nil {
			t.Fatalf("missing canonical brief for %q at %s: %v", name, briefPath, err)
		}

		// Verify checked-in Antigravity Custom Agent is byte-for-byte in sync with canonical brief
		rendered, err := rolesCat.RenderAntigravityAgent(role, string(briefBytes))
		if err != nil {
			t.Fatalf("RenderAntigravityAgent(%q) failed: %v", name, err)
		}
		agentPath := filepath.Join("..", "..", "..", "harness", "plugins", "autonomous-orchestrator", "agents", role.Name+".md")
		checkedIn, err := os.ReadFile(agentPath)
		if err != nil {
			t.Fatalf("missing plugin Custom Agent for %q at %s: %v", name, agentPath, err)
		}
		if string(checkedIn) != rendered {
			t.Errorf("plugin Custom Agent %s drifted from canonical role brief %s", agentPath, briefPath)
		}
	}
}

func TestRolesHarnessTierBindings(t *testing.T) {
	rolesCat, err := LoadEmbeddedRoles()
	if err != nil {
		t.Fatalf("LoadEmbeddedRoles failed: %v", err)
	}

	cases := []struct {
		harness string
		tier    string
		want    string
	}{
		{"antigravity", "fast", "flash_lite"},
		{"antigravity-app", "balanced", "flash"},
		{"antigravity-cli", "frontier", "pro"},
		{"claude-code", "fast", "haiku"},
		{"claude-code", "balanced", "sonnet"},
		{"claude-code", "adversarial", "opus"},
		{"generic", "frontier", "tier:frontier"},
		{"generic", "balanced", "tier:balanced"},
	}

	for _, tc := range cases {
		got, err := rolesCat.ResolveRoleModel(tc.harness, tc.tier)
		if err != nil {
			t.Errorf("ResolveRoleModel(%q, %q) error: %v", tc.harness, tc.tier, err)
		}
		if got != tc.want {
			t.Errorf("ResolveRoleModel(%q, %q) = %q, want %q", tc.harness, tc.tier, got, tc.want)
		}
	}
}

func TestRolesGuardedFailures(t *testing.T) {
	tempDir := t.TempDir()

	// 1. Missing file
	if _, err := LoadRolesFile(filepath.Join(tempDir, "missing.json")); err == nil {
		t.Errorf("expected error for missing roles file")
	}

	// 2. Invalid tier rejected
	badTier := filepath.Join(tempDir, "bad_tier.json")
	_ = os.WriteFile(badTier, []byte(`{
		"roles": {
			"x": {"name": "x", "description": "desc", "tier": "turbo", "brief_path": "harness/roles/x.md"}
		}
	}`), 0644)
	if _, err := LoadRolesFile(badTier); err == nil || !strings.Contains(err.Error(), "invalid tier") {
		t.Errorf("expected invalid tier error, got %v", err)
	}

	// 3. Missing brief_path rejected
	missingBrief := filepath.Join(tempDir, "missing_brief.json")
	_ = os.WriteFile(missingBrief, []byte(`{
		"roles": {
			"x": {"name": "x", "description": "desc", "tier": "fast"}
		}
	}`), 0644)
	if _, err := LoadRolesFile(missingBrief); err == nil || !strings.Contains(err.Error(), "brief_path") {
		t.Errorf("expected missing brief_path error, got %v", err)
	}

	// 4. Unsupported harness rejected
	rolesCat, _ := LoadEmbeddedRoles()
	if _, err := rolesCat.ResolveRoleModel("unknown-harness", "fast"); err == nil {
		t.Errorf("expected error for unsupported harness")
	}
	if _, err := rolesCat.ResolveRoleModel("antigravity", "nonexistent-tier"); err == nil {
		t.Errorf("expected error for unknown tier")
	}
}
