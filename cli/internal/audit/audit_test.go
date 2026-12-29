package audit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cooper-Wallace/agentkit/cli/internal/apply"
)

func setupStandardEnvironment(t *testing.T) (string, AuditOptions) {
	tempDir := t.TempDir()
	homeDir := filepath.Join(tempDir, "home")
	geminiDir := filepath.Join(homeDir, ".gemini")
	settingsPath := filepath.Join(geminiDir, "antigravity-cli", "settings.json")
	mcpPath := filepath.Join(geminiDir, "config", "mcp_config.json")
	orchPath := filepath.Join(geminiDir, "config", "orchestration.json")
	pluginsDir := filepath.Join(geminiDir, "config", "plugins")

	// Set PATH to include home/.local/bin
	localBin := filepath.Join(homeDir, ".local", "bin")
	origPath := os.Getenv("PATH")
	_ = os.Setenv("PATH", localBin+":"+origPath)

	// Create dummy directives
	directivesSrc := filepath.Join(tempDir, "AGENTS.md")
	_ = os.WriteFile(directivesSrc, []byte("# Directives"), 0644)

	// Create dummy plugins source with executable scripts
	pluginsSrc := filepath.Join(tempDir, "plugins_src")
	for _, p := range []string{"autonomous-orchestrator", "quota-guardian", "wake-lock"} {
		pDir := filepath.Join(pluginsSrc, p)
		pScripts := filepath.Join(pDir, "scripts")
		_ = os.MkdirAll(pScripts, 0755)
		_ = os.WriteFile(filepath.Join(pDir, "plugin.json"), []byte(`{"name":"`+p+`"}`), 0644)
		script := filepath.Join(pScripts, "hook.sh")
		_ = os.WriteFile(script, []byte("#!/bin/bash"), 0755)
	}

	// Create dummy skills source
	skillsSrc := filepath.Join(tempDir, "skills_src")
	_ = os.MkdirAll(skillsSrc, 0755)

	opts := AuditOptions{
		SettingsPath:        settingsPath,
		MCPPath:             mcpPath,
		GeminiDir:           geminiDir,
		OrchestrationPath:   orchPath,
		PluginsDir:          pluginsDir,
		GlobalDirectivesDir: geminiDir,
		ProjectSkillsDir:    skillsSrc,
		HomeDir:             homeDir,
	}

	// Apply everything cleanly
	_, err := apply.Apply(apply.ApplyOptions{
		SettingsPath:        settingsPath,
		MCPPath:             mcpPath,
		GeminiDir:           geminiDir,
		OrchestrationPath:   orchPath,
		PluginsDir:          pluginsDir,
		PluginsSrcDir:       pluginsSrc,
		GlobalDirectivesSrc: directivesSrc,
		ProjectSkillsDir:    skillsSrc,
		ModelProfile:        "carbon-flash",
		HomeDir:             homeDir,
	})
	if err != nil {
		t.Fatalf("setup apply failed: %v", err)
	}

	return origPath, opts
}

func TestAuditCompliant(t *testing.T) {
	origPath, opts := setupStandardEnvironment(t)
	defer os.Setenv("PATH", origPath)

	res, err := Run(opts)
	if err != nil {
		t.Fatalf("Audit Run failed: %v", err)
	}

	if res.TotalChecks != 15 {
		t.Errorf("expected 15 checks, got %d", res.TotalChecks)
	}
	if !res.Compliant {
		t.Errorf("expected Compliant true, got %d/%d passed", res.PassedChecks, res.TotalChecks)
		for _, c := range res.Checks {
			if !c.Passed {
				t.Logf("Failed check: %s (%s)", c.Name, c.Message)
			}
		}
	}
	if res.ComplianceScore != 100 {
		t.Errorf("expected compliance score 100, got %d", res.ComplianceScore)
	}

	formatted := FormatAudit(res)
	if !strings.Contains(formatted, "[SUCCESS]") {
		t.Errorf("expected [SUCCESS] in formatted audit: %s", formatted)
	}
}

func TestAuditNonCompliant(t *testing.T) {
	tempDir := t.TempDir()
	homeDir := filepath.Join(tempDir, "home")
	geminiDir := filepath.Join(homeDir, ".gemini")

	opts := AuditOptions{
		SettingsPath: filepath.Join(geminiDir, "settings.json"),
		MCPPath:      filepath.Join(geminiDir, "mcp.json"),
		GeminiDir:    geminiDir,
		HomeDir:      homeDir,
	}

	res, err := Run(opts)
	if err != nil {
		t.Fatalf("Audit Run failed: %v", err)
	}

	if res.TotalChecks != 15 {
		t.Errorf("expected 15 checks, got %d", res.TotalChecks)
	}
	if res.Compliant {
		t.Errorf("expected Compliant false for empty environment")
	}

	formatted := FormatAudit(res)
	if !strings.Contains(formatted, "[NON-COMPLIANT]") {
		t.Errorf("expected [NON-COMPLIANT] in formatted audit: %s", formatted)
	}

	// JSON check
	data, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("marshal audit json failed: %v", err)
	}
	var roundTrip AuditResult
	if err := json.Unmarshal(data, &roundTrip); err != nil {
		t.Fatalf("unmarshal audit json failed: %v", err)
	}
	if roundTrip.TotalChecks != 15 {
		t.Errorf("round trip total checks mismatch: %d", roundTrip.TotalChecks)
	}
}

func TestAuditFixFlag(t *testing.T) {
	tempDir := t.TempDir()
	homeDir := filepath.Join(tempDir, "home")
	geminiDir := filepath.Join(homeDir, ".gemini")
	settingsFile := filepath.Join(geminiDir, "antigravity-cli", "settings.json")
	mcpFile := filepath.Join(geminiDir, "config", "mcp_config.json")
	orchFile := filepath.Join(geminiDir, "config", "orchestration.json")
	pluginsDir := filepath.Join(geminiDir, "config", "plugins")

	// Set PATH to include local bin
	localBin := filepath.Join(homeDir, ".local", "bin")
	origPath := os.Getenv("PATH")
	_ = os.Setenv("PATH", localBin+":"+origPath)
	defer os.Setenv("PATH", origPath)

	// Pre-create directive file at geminiDir/AGENTS.md
	_ = os.MkdirAll(geminiDir, 0755)
	_ = os.WriteFile(filepath.Join(geminiDir, "AGENTS.md"), []byte("# Directives"), 0644)

	// Pre-create dummy plugins
	for _, p := range []string{"autonomous-orchestrator", "quota-guardian", "wake-lock"} {
		pDir := filepath.Join(pluginsDir, p)
		_ = os.MkdirAll(filepath.Join(pDir, "scripts"), 0755)
		_ = os.WriteFile(filepath.Join(pDir, "plugin.json"), []byte(`{"name":"`+p+`"}`), 0644)
	}

	// Run audit with Fix: true on incomplete environment
	opts := AuditOptions{
		SettingsPath:      settingsFile,
		MCPPath:           mcpFile,
		GeminiDir:         geminiDir,
		OrchestrationPath: orchFile,
		PluginsDir:        pluginsDir,
		HomeDir:           homeDir,
		Fix:               true,
	}

	res, err := Run(opts)
	if err != nil {
		t.Fatalf("Run with Fix failed: %v", err)
	}
	if res.PassedChecks <= 6 {
		t.Errorf("expected fix to increase passed checks, got %d", res.PassedChecks)
	}
}

func TestAuditProjectDirectives(t *testing.T) {
	origPath, baseOpts := setupStandardEnvironment(t)
	defer os.Setenv("PATH", origPath)

	// 1. Happy path: concise AGENTS.md (<= 80 lines) -> 16 checks, compliant
	happyDir := filepath.Join(t.TempDir(), "happy-proj")
	if err := os.MkdirAll(happyDir, 0755); err != nil {
		t.Fatalf("mkdir happyDir failed: %v", err)
	}
	conciseContent := strings.Repeat("# Line\n", 40)
	if err := os.WriteFile(filepath.Join(happyDir, "AGENTS.md"), []byte(conciseContent), 0644); err != nil {
		t.Fatalf("write concise AGENTS.md failed: %v", err)
	}

	happyOpts := baseOpts
	happyOpts.ProjectDir = happyDir
	res, err := Run(happyOpts)
	if err != nil {
		t.Fatalf("Audit Run (happy project dir) failed: %v", err)
	}
	if res.TotalChecks != 16 {
		t.Errorf("expected 16 checks, got %d", res.TotalChecks)
	}
	if !res.Compliant {
		t.Errorf("expected Compliant true, got %d/%d", res.PassedChecks, res.TotalChecks)
	}
	last := res.Checks[len(res.Checks)-1]
	if last.ID != 16 || last.Name != "project_directives_progressive_disclosure" || last.Status != "pass" || !last.Passed {
		t.Errorf("unexpected check 16 result: %+v", last)
	}

	// GEMINI.md fallback check
	geminiOnlyDir := filepath.Join(t.TempDir(), "gemini-fallback")
	_ = os.MkdirAll(geminiOnlyDir, 0755)
	_ = os.WriteFile(filepath.Join(geminiOnlyDir, "GEMINI.md"), []byte("# Concise Gemini\n"), 0644)
	fallbackCheck := CheckProjectDirectives(geminiOnlyDir)
	if fallbackCheck.Status != "pass" || !fallbackCheck.Passed {
		t.Errorf("expected GEMINI.md fallback to pass, got %+v", fallbackCheck)
	}

	// 2. Guarded warning: AGENTS.md > 120 lines -> warn, non-compliant
	warnDir := filepath.Join(t.TempDir(), "warn-proj")
	if err := os.MkdirAll(warnDir, 0755); err != nil {
		t.Fatalf("mkdir warnDir failed: %v", err)
	}
	bloatedContent := strings.Repeat("# Bloated directive line\n", MaxProjectAgentsLines+5)
	if err := os.WriteFile(filepath.Join(warnDir, "AGENTS.md"), []byte(bloatedContent), 0644); err != nil {
		t.Fatalf("write bloated AGENTS.md failed: %v", err)
	}

	warnOpts := baseOpts
	warnOpts.ProjectDir = warnDir
	res, err = Run(warnOpts)
	if err != nil {
		t.Fatalf("Audit Run (warn project dir) failed: %v", err)
	}
	if res.TotalChecks != 16 {
		t.Errorf("expected 16 checks, got %d", res.TotalChecks)
	}
	if res.Compliant {
		t.Errorf("expected Compliant false when AGENTS.md exceeds %d lines", MaxProjectAgentsLines)
	}
	last = res.Checks[len(res.Checks)-1]
	if last.Status != "warn" || last.Passed {
		t.Errorf("expected warn & Passed=false, got %+v", last)
	}
	if !strings.Contains(last.Message, "progressive disclosure") {
		t.Errorf("expected progressive disclosure recommendation in message, got %q", last.Message)
	}

	// 3. Guarded failure: missing AGENTS.md and GEMINI.md -> fail, non-compliant
	missingDir := filepath.Join(t.TempDir(), "missing-proj")
	if err := os.MkdirAll(missingDir, 0755); err != nil {
		t.Fatalf("mkdir missingDir failed: %v", err)
	}

	missingOpts := baseOpts
	missingOpts.ProjectDir = missingDir
	res, err = Run(missingOpts)
	if err != nil {
		t.Fatalf("Audit Run (missing project dir) failed: %v", err)
	}
	if res.TotalChecks != 16 {
		t.Errorf("expected 16 checks, got %d", res.TotalChecks)
	}
	if res.Compliant {
		t.Errorf("expected Compliant false when AGENTS.md is missing")
	}
	last = res.Checks[len(res.Checks)-1]
	if last.Status != "fail" || last.Passed {
		t.Errorf("expected fail & Passed=false, got %+v", last)
	}
}

func TestAuditAntigravityAppGovernance(t *testing.T) {
	origPath, baseOpts := setupStandardEnvironment(t)
	defer os.Setenv("PATH", origPath)

	appConfigPath := filepath.Join(baseOpts.GeminiDir, "config", "config.json")

	// Seed an initial App config with missing permissions
	if err := os.WriteFile(appConfigPath, []byte(`{"userSettings":{"permissionGrantsV2Migrated":true}}`), 0600); err != nil {
		t.Fatal(err)
	}

	// 1. Dual audit auto-detects config.json -> 21 checks (15 CLI/shared + 6 App), initially non-compliant
	res, err := Run(baseOpts)
	if err != nil {
		t.Fatalf("dual Audit Run failed: %v", err)
	}
	if res.TotalChecks != 21 {
		t.Errorf("expected 21 checks in dual mode, got %d", res.TotalChecks)
	}
	if res.Compliant {
		t.Errorf("expected dual audit to fail before applying App permissions")
	}
	if res.AppConfigPath != appConfigPath {
		t.Errorf("expected AppConfigPath=%s, got %s", appConfigPath, res.AppConfigPath)
	}

	// 2. CLI-only override ignores App config.json -> 15 checks, 100% compliant
	cliOpts := baseOpts
	cliOpts.Harness = "antigravity-cli"
	cliRes, err := Run(cliOpts)
	if err != nil {
		t.Fatalf("antigravity-cli Audit Run failed: %v", err)
	}
	if cliRes.TotalChecks != 15 || !cliRes.Compliant {
		t.Errorf("expected 15 compliant checks in antigravity-cli mode, got %d/%d", cliRes.PassedChecks, cliRes.TotalChecks)
	}

	// 3. Audit --fix remediates App config.json -> 21/21 compliant
	fixOpts := baseOpts
	fixOpts.Fix = true
	fixedRes, err := Run(fixOpts)
	if err != nil {
		t.Fatalf("dual Audit --fix failed: %v", err)
	}
	if !fixedRes.Compliant || fixedRes.TotalChecks != 21 {
		t.Errorf("expected 21/21 compliant after --fix, got %d/%d", fixedRes.PassedChecks, fixedRes.TotalChecks)
		for _, c := range fixedRes.Checks {
			if !c.Passed {
				t.Logf("Failed check: %s (%s)", c.Name, c.Message)
			}
		}
	}
	formatted := FormatAudit(fixedRes)
	if !strings.Contains(formatted, "Target App Config:") {
		t.Errorf("expected Target App Config line in FormatAudit output: %s", formatted)
	}

	// 4. App-only audit passes without CLI-only checks
	appOnlyOpts := baseOpts
	appOnlyOpts.Harness = "antigravity-app"
	appRes, err := Run(appOnlyOpts)
	if err != nil {
		t.Fatalf("antigravity-app Audit Run failed: %v", err)
	}
	if !appRes.Compliant {
		t.Errorf("expected antigravity-app audit compliant, got %d/%d", appRes.PassedChecks, appRes.TotalChecks)
	}
	if appRes.SettingsPath != "" {
		t.Errorf("expected empty SettingsPath in antigravity-app audit, got %s", appRes.SettingsPath)
	}

	// 5. Guarded failure: disabled terminal sandbox & disabled plugin fail App audit
	data, _ := os.ReadFile(appConfigPath)
	var cfg map[string]interface{}
	_ = json.Unmarshal(data, &cfg)
	cfg["userSettings"].(map[string]interface{})["enableTerminalSandbox"] = false
	cfg["plugins"].(map[string]interface{})["quota-guardian"].(map[string]interface{})["enabled"] = false
	updated, _ := json.MarshalIndent(cfg, "", "  ")
	_ = os.WriteFile(appConfigPath, updated, 0600)

	degradedRes, err := Run(appOnlyOpts)
	if err != nil {
		t.Fatalf("degraded antigravity-app Audit Run failed: %v", err)
	}
	if degradedRes.Compliant {
		t.Errorf("expected non-compliant when sandbox and plugin are disabled")
	}

	// 6. Guarded failure: unsupported harness returns error
	badHarness := baseOpts
	badHarness.Harness = "bogus"
	if _, err := Run(badHarness); err == nil {
		t.Errorf("expected error for unsupported harness")
	}
}

func TestAuditDefaultEmbeddedFixAndCompliance(t *testing.T) {
	t.Setenv("AGENTKIT_DATA_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")

	emptyCWD := t.TempDir()
	origCWD, _ := os.Getwd()
	if err := os.Chdir(emptyCWD); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(origCWD) }()

	tempDir := t.TempDir()
	homeDir := filepath.Join(tempDir, "home")
	geminiDir := filepath.Join(homeDir, ".gemini")
	dataDir := filepath.Join(tempDir, "data")

	localBin := filepath.Join(homeDir, ".local", "bin")
	t.Setenv("PATH", localBin+":"+os.Getenv("PATH"))

	res, err := Run(AuditOptions{
		GeminiDir: geminiDir,
		HomeDir:   homeDir,
		DataDir:   dataDir,
		Fix:       true,
	})
	if err != nil {
		t.Fatalf("Audit Run with Fix failed: %v", err)
	}
	if !res.Compliant {
		for _, c := range res.Checks {
			if !c.Passed {
				t.Logf("Failed check: %s (%s)", c.Name, c.Message)
			}
		}
		t.Fatalf("expected 100%% compliant after embedded Audit --fix, got %d/%d", res.PassedChecks, res.TotalChecks)
	}

	if _, err := os.Stat(filepath.Join(dataDir, "rules", "AGENTS.md")); err != nil {
		t.Errorf("expected materialized directives in dataDir: %v", err)
	}
	skillsBytes, err := os.ReadFile(filepath.Join(geminiDir, "config", "skills.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(skillsBytes), filepath.Join(dataDir, "skills")) {
		t.Errorf("expected skills.json to reference %s, got %s", filepath.Join(dataDir, "skills"), string(skillsBytes))
	}
}

func TestAuditSourceDirAndGuardedFailure(t *testing.T) {
	tempDir := t.TempDir()
	homeDir := filepath.Join(tempDir, "home")
	geminiDir := filepath.Join(homeDir, ".gemini")

	// Guarded failure: non-existent --source-dir
	if _, err := Run(AuditOptions{
		GeminiDir: geminiDir,
		HomeDir:   homeDir,
		SourceDir: filepath.Join(tempDir, "missing-repo"),
	}); err == nil {
		t.Errorf("expected error for missing SourceDir in audit")
	}

	// Valid --source-dir checks <sourceDir>/project/skills in skills.json
	srcRepo := filepath.Join(tempDir, "src-repo")
	srcSkills := filepath.Join(srcRepo, "project", "skills")
	_ = os.MkdirAll(srcSkills, 0755)
	skillsPath := filepath.Join(geminiDir, "config", "skills.json")
	_ = os.MkdirAll(filepath.Dir(skillsPath), 0755)
	skillsJSON, _ := json.Marshal(map[string]interface{}{
		"entries": []map[string]string{{"path": srcSkills}},
	})
	_ = os.WriteFile(skillsPath, skillsJSON, 0644)

	res, err := Run(AuditOptions{
		GeminiDir: geminiDir,
		HomeDir:   homeDir,
		SourceDir: srcRepo,
	})
	if err != nil {
		t.Fatalf("Audit Run with SourceDir failed: %v", err)
	}
	foundPass := false
	for _, c := range res.Checks {
		if c.Name == "global_skills_registry_configured" && c.Passed {
			foundPass = true
		}
	}
	if !foundPass {
		t.Errorf("expected global_skills_registry_configured to pass for SourceDir")
	}
}
