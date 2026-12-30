package agentkit

import (
	"io/fs"
	"strings"
	"testing"
)

func TestPersonalVoiceSkillEmbeddedAndSanitised(t *testing.T) {
	skillPath := "project/skills/personal-voice/SKILL.md"
	rawSkill, err := fs.ReadFile(RuntimeAssetsFS, skillPath)
	if err != nil {
		t.Fatalf("expected embedded skill %s: %v", skillPath, err)
	}
	skill := string(rawSkill)

	requiredSnippets := []string{
		"name: personal-voice",
		"AgentVault/Voice",
		"$AGENTKIT_AGENTVAULT_PATH/Voice",
		"Safe Degrade",
	}
	for _, snippet := range requiredSnippets {
		if !strings.Contains(skill, snippet) {
			t.Errorf("embedded %s missing expected directive %q", skillPath, snippet)
		}
	}

	// Guarded hygiene check: public skill must never hardcode user home paths or leak private samples.
	forbiddenSnippets := []string{
		"/home/cooper",
		"/Users/cooper",
		"quadrotor",
		"OAK-D",
	}
	for _, forbidden := range forbiddenSnippets {
		if strings.Contains(skill, forbidden) {
			t.Errorf("embedded %s must not contain private or hardcoded snippet %q", skillPath, forbidden)
		}
	}

	// Guarded missing-asset check: non-existent skill path must return fs.ErrNotExist.
	if _, err := fs.ReadFile(RuntimeAssetsFS, "project/skills/nonexistent-voice/SKILL.md"); err == nil {
		t.Errorf("expected error reading nonexistent embedded skill path, got nil")
	}

	rawRules, err := fs.ReadFile(RuntimeAssetsFS, "harness/rules/AGENTS.md")
	if err != nil {
		t.Fatalf("expected embedded harness/rules/AGENTS.md: %v", err)
	}
	if !strings.Contains(string(rawRules), "personal-voice") {
		t.Errorf("embedded harness/rules/AGENTS.md missing personal-voice boundary directive")
	}
}
