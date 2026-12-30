package apply

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplyHermetic(t *testing.T) {
	tempDir := t.TempDir()
	homeDir := filepath.Join(tempDir, "home")
	geminiDir := filepath.Join(homeDir, ".gemini")
	settingsFile := filepath.Join(geminiDir, "antigravity-cli", "settings.json")
	mcpFile := filepath.Join(geminiDir, "config", "mcp_config.json")
	orchFile := filepath.Join(geminiDir, "config", "orchestration.json")
	pluginsDir := filepath.Join(geminiDir, "config", "plugins")

	// Create dummy directives source
	directivesSrc := filepath.Join(tempDir, "source_AGENTS.md")
	_ = os.WriteFile(directivesSrc, []byte("# Directives"), 0644)

	// Create dummy plugins source
	pluginsSrc := filepath.Join(tempDir, "source_plugins")
	p1Dir := filepath.Join(pluginsSrc, "test-plugin")
	p1Scripts := filepath.Join(p1Dir, "scripts")
	_ = os.MkdirAll(p1Scripts, 0755)
	_ = os.WriteFile(filepath.Join(p1Dir, "plugin.json"), []byte(`{"name":"test-plugin"}`), 0644)
	_ = os.WriteFile(filepath.Join(p1Scripts, "run.sh"), []byte("#!/bin/bash\necho ok"), 0644)

	// Create dummy skills source
	skillsSrc := filepath.Join(tempDir, "source_skills")
	_ = os.MkdirAll(skillsSrc, 0755)

	// Pre-create settings with a custom permission
	_ = os.MkdirAll(filepath.Dir(settingsFile), 0755)
	initialSettings := map[string]interface{}{
		"permissions": map[string]interface{}{
			"allow": []string{"command(my_custom_tool)"},
			"deny":  []string{"command(my_custom_deny)"},
		},
	}
	sb, _ := json.Marshal(initialSettings)
	_ = os.WriteFile(settingsFile, sb, 0644)

	// Run Apply
	res, err := Apply(ApplyOptions{
		SettingsPath:        settingsFile,
		MCPPath:             mcpFile,
		GeminiDir:           geminiDir,
		OrchestrationPath:   orchFile,
		PluginsDir:          pluginsDir,
		PluginsSrcDir:       pluginsSrc,
		GlobalDirectivesSrc: directivesSrc,
		ProjectSkillsDir:    skillsSrc,
		ModelProfile:        "carbon-flash",
		HomeDir:             homeDir,
		LinkHome:            true,
	})
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	if !res.Success {
		t.Errorf("expected res.Success true")
	}

	// 1. Verify backup was created
	if res.BackupPath == "" {
		t.Errorf("expected backup path for existing settings file")
	} else if _, err := os.Stat(res.BackupPath); err != nil {
		t.Errorf("backup file does not exist: %v", err)
	}

	// 2. Verify settings file updated & custom permission preserved
	data, err := os.ReadFile(settingsFile)
	if err != nil {
		t.Fatalf("read settings failed: %v", err)
	}
	var updated map[string]interface{}
	_ = json.Unmarshal(data, &updated)
	perms := updated["permissions"].(map[string]interface{})["allow"].([]interface{})
	hasCustom := false
	for _, p := range perms {
		if p == "command(my_custom_tool)" {
			hasCustom = true
			break
		}
	}
	if !hasCustom {
		t.Errorf("custom permission was erased!")
	}
	denyPerms := updated["permissions"].(map[string]interface{})["deny"].([]interface{})
	hasCustomDeny := false
	hasGhMergeDeny := false
	for _, p := range denyPerms {
		if p == "command(my_custom_deny)" {
			hasCustomDeny = true
		}
		if p == "command(gh pr merge)" {
			hasGhMergeDeny = true
		}
	}
	if !hasCustomDeny {
		t.Errorf("custom deny permission was erased!")
	}
	if !hasGhMergeDeny {
		t.Errorf("standard deny permission command(gh pr merge) was not merged!")
	}
	if updated["orchestrationProfile"] != "carbon-flash" {
		t.Errorf("expected orchestrationProfile 'carbon-flash', got %v", updated["orchestrationProfile"])
	}

	// 3. Verify directives symlinked
	agentsLink := filepath.Join(geminiDir, "AGENTS.md")
	target, err := os.Readlink(agentsLink)
	if err != nil || target != directivesSrc {
		t.Errorf("AGENTS.md symlink mismatch: target=%s, err=%v", target, err)
	}
	geminiLink := filepath.Join(geminiDir, "GEMINI.md")
	target2, err := os.Readlink(geminiLink)
	if err != nil || target2 != directivesSrc {
		t.Errorf("GEMINI.md symlink mismatch: target=%s, err=%v", target2, err)
	}

	// 4. Verify orchestration.json
	orchData, err := os.ReadFile(orchFile)
	if err != nil {
		t.Errorf("orchestration file missing: %v", err)
	}
	if !strings.Contains(string(orchData), "carbon-flash") {
		t.Errorf("expected carbon-flash in orchestration.json")
	}

	// 5. Verify MCP servers
	mcpData, err := os.ReadFile(mcpFile)
	if err != nil {
		t.Errorf("mcp file missing: %v", err)
	}
	var mcpMap map[string]interface{}
	_ = json.Unmarshal(mcpData, &mcpMap)
	srvs := mcpMap["mcpServers"].(map[string]interface{})
	if _, ok := srvs["github"]; !ok {
		t.Errorf("expected github server in mcpServers")
	}

	// 6. Verify plugins deployed
	destScript := filepath.Join(pluginsDir, "test-plugin", "scripts", "run.sh")
	info, err := os.Stat(destScript)
	if err != nil {
		t.Errorf("deployed plugin script missing: %v", err)
	} else if info.Mode()&0111 == 0 {
		t.Errorf("deployed plugin script is not executable: %v", info.Mode())
	}

	// 7. Verify skills.json
	skillsFile := filepath.Join(geminiDir, "config", "skills.json")
	skData, err := os.ReadFile(skillsFile)
	if err != nil {
		t.Errorf("skills file missing: %v", err)
	}
	if !strings.Contains(string(skData), skillsSrc) {
		t.Errorf("skills.json missing skillsSrc")
	}
}

func TestApplyDryRun(t *testing.T) {
	tempDir := t.TempDir()
	homeDir := filepath.Join(tempDir, "home")
	settingsFile := filepath.Join(homeDir, "settings.json")

	res, err := Apply(ApplyOptions{
		SettingsPath: settingsFile,
		DryRun:       true,
		HomeDir:      homeDir,
	})
	if err != nil {
		t.Fatalf("Apply dry-run failed: %v", err)
	}
	if !res.DryRun {
		t.Errorf("expected DryRun true in result")
	}
	if _, err := os.Stat(settingsFile); err == nil {
		t.Errorf("settings file was created in dry-run mode!")
	}
}

func TestApplyProfileSwitch(t *testing.T) {
	tempDir := t.TempDir()
	homeDir := filepath.Join(tempDir, "home")
	geminiDir := filepath.Join(homeDir, ".gemini")
	settingsFile := filepath.Join(geminiDir, "settings.json")
	orchFile := filepath.Join(geminiDir, "config", "orchestration.json")

	// Apply flash-high
	res, err := Apply(ApplyOptions{
		SettingsPath:      settingsFile,
		OrchestrationPath: orchFile,
		GeminiDir:         geminiDir,
		ModelProfile:      "flash-high",
		HomeDir:           homeDir,
		NoMCP:             true,
		NoPlugins:         true,
	})
	if err != nil {
		t.Fatalf("Apply flash-high failed: %v", err)
	}
	if res.ConfiguredProfile != "flash-high" {
		t.Errorf("expected configured profile 'flash-high', got %s", res.ConfiguredProfile)
	}

	data, _ := os.ReadFile(settingsFile)
	var sMap map[string]interface{}
	_ = json.Unmarshal(data, &sMap)
	if sMap["orchestrationProfile"] != "flash-high" {
		t.Errorf("expected orchestrationProfile 'flash-high', got %v", sMap["orchestrationProfile"])
	}
}

func TestInterpolateVar(t *testing.T) {
	home := "/home/testuser"
	os.Setenv("TEST_VAR_123", "secret_token")
	defer os.Unsetenv("TEST_VAR_123")

	origSQL := os.Getenv("SQLITE_DEV_DB")
	os.Unsetenv("SQLITE_DEV_DB")
	defer func() {
		if origSQL != "" {
			_ = os.Setenv("SQLITE_DEV_DB", origSQL)
		}
	}()

	res1 := interpolateVar("${TEST_VAR_123}", home)
	if res1 != "secret_token" {
		t.Errorf("expected secret_token, got %s", res1)
	}

	res2 := interpolateVar("${NONEXISTENT_VAR:-$HOME/default.db}", home)
	if res2 != "/home/testuser/default.db" {
		t.Errorf("expected /home/testuser/default.db, got %s", res2)
	}

	res3 := interpolateVar("${SQLITE_DEV_DB}", home)
	if res3 != "/home/testuser/dev.db" {
		t.Errorf("expected /home/testuser/dev.db, got %s", res3)
	}
}

func TestApplyAntigravityAppGovernance(t *testing.T) {
	tempDir := t.TempDir()
	homeDir := filepath.Join(tempDir, "home")
	geminiDir := filepath.Join(homeDir, ".gemini")
	settingsFile := filepath.Join(geminiDir, "antigravity-cli", "settings.json")
	appConfigFile := filepath.Join(geminiDir, "config", "config.json")

	// Seed an existing Antigravity App config.json with custom settings & plugins
	_ = os.MkdirAll(filepath.Dir(appConfigFile), 0755)
	initialAppCfg := `{
  "plugins": {
    "gmail": { "installedFrom": { "id": "gmail" } }
  },
  "sidecars": {
    "swarm/swarm_board": { "schemaVersion": 1 }
  },
  "userSettings": {
    "globalPermissionGrants": {
      "allow": ["command(my_app_tool)"],
      "deny": ["command(sudo)"]
    },
    "permissionGrantsV2Migrated": true,
    "remoteControlEnabled": true,
    "remoteControlHostname": "test-host"
  }
}`
	if err := os.WriteFile(appConfigFile, []byte(initialAppCfg), 0600); err != nil {
		t.Fatal(err)
	}

	// 1. Default dual harness ("antigravity") auto-detects and updates both CLI and App
	res, err := Apply(ApplyOptions{
		SettingsPath: settingsFile,
		GeminiDir:    geminiDir,
		HomeDir:      homeDir,
		NoMCP:        true,
		NoPlugins:    false,
	})
	if err != nil {
		t.Fatalf("dual Apply failed: %v", err)
	}
	if res.AppConfigPath != appConfigFile {
		t.Errorf("expected AppConfigPath=%s, got %s", appConfigFile, res.AppConfigPath)
	}
	if res.AppBackupPath == "" {
		t.Errorf("expected AppBackupPath to be created")
	}
	if len(res.AppAddedPermissions) == 0 {
		t.Errorf("expected AppAddedPermissions to be populated")
	}

	data, err := os.ReadFile(appConfigFile)
	if err != nil {
		t.Fatalf("read updated App config failed: %v", err)
	}
	var updated map[string]interface{}
	if err := json.Unmarshal(data, &updated); err != nil {
		t.Fatalf("unmarshal updated App config failed: %v", err)
	}

	us := updated["userSettings"].(map[string]interface{})
	if us["remoteControlHostname"] != "test-host" {
		t.Errorf("remoteControlHostname was lost: %v", us["remoteControlHostname"])
	}
	grants := us["globalPermissionGrants"].(map[string]interface{})
	allowList := grants["allow"].([]interface{})
	allowSet := make(map[string]bool)
	for _, item := range allowList {
		if s, ok := item.(string); ok {
			allowSet[s] = true
		}
	}
	for _, want := range []string{
		"command(my_app_tool)",
		"command(git status)",
		"command(agentkit hook headroom-wrap)",
		"read_file(" + filepath.Join(homeDir, "Documents", "AgentVault") + ")",
		"write_file(" + filepath.Join(homeDir, "Projects", "agentkit") + ")",
	} {
		if !allowSet[want] {
			t.Errorf("expected %q in App globalPermissionGrants.allow", want)
		}
	}
	denyList := grants["deny"].([]interface{})
	denySet := make(map[string]bool)
	for _, item := range denyList {
		if s, ok := item.(string); ok {
			denySet[s] = true
		}
	}
	for _, wantDeny := range []string{
		"command(sudo)",
		"command(gh pr merge)",
		"command(regex:gh pr merge .*)",
		"command(gh repo delete)",
		"command(regex:gh repo delete .*)",
	} {
		if !denySet[wantDeny] {
			t.Errorf("expected %q in App globalPermissionGrants.deny, got %v", wantDeny, denyList)
		}
	}
	plugins := updated["plugins"].(map[string]interface{})
	if plugins["gmail"] == nil {
		t.Errorf("expected existing gmail plugin entry to be preserved")
	}
	for _, pName := range []string{"autonomous-orchestrator", "quota-guardian", "wake-lock"} {
		pMap, ok := plugins[pName].(map[string]interface{})
		if !ok || pMap["enabled"] != true {
			t.Errorf("expected standard plugin %q enabled in config.json, got %v", pName, plugins[pName])
		}
	}

	// 2. App-only mode does not create CLI settings.json
	appOnlyDir := filepath.Join(t.TempDir(), "home")
	appOnlyGemini := filepath.Join(appOnlyDir, ".gemini")
	appOnlyCLI := filepath.Join(appOnlyGemini, "antigravity-cli", "settings.json")
	appOnlyCfg := filepath.Join(appOnlyGemini, "config", "config.json")

	resApp, err := Apply(ApplyOptions{
		Harness:   "antigravity-app",
		GeminiDir: appOnlyGemini,
		HomeDir:   appOnlyDir,
		NoMCP:     true,
		NoPlugins: true,
	})
	if err != nil {
		t.Fatalf("antigravity-app Apply failed: %v", err)
	}
	if resApp.SettingsPath != "" {
		t.Errorf("expected empty SettingsPath in antigravity-app mode, got %s", resApp.SettingsPath)
	}
	if _, err := os.Stat(appOnlyCLI); !os.IsNotExist(err) {
		t.Errorf("CLI settings.json should not be created in antigravity-app mode")
	}
	if _, err := os.Stat(appOnlyCfg); err != nil {
		t.Errorf("App config.json should be created in antigravity-app mode: %v", err)
	}

	// 3. CLI-only mode leaves App config untouched
	cliOnlyCfg := filepath.Join(t.TempDir(), "config.json")
	_ = os.WriteFile(cliOnlyCfg, []byte(`{"userSettings":{"untouched":true}}`), 0600)
	_, err = Apply(ApplyOptions{
		Harness:       "antigravity-cli",
		SettingsPath:  filepath.Join(t.TempDir(), "settings.json"),
		AppConfigPath: cliOnlyCfg,
		HomeDir:       homeDir,
		NoMCP:         true,
		NoPlugins:     true,
	})
	if err != nil {
		t.Fatalf("antigravity-cli Apply failed: %v", err)
	}
	rawUntouched, _ := os.ReadFile(cliOnlyCfg)
	if !strings.Contains(string(rawUntouched), `"untouched":true`) || strings.Contains(string(rawUntouched), "globalPermissionGrants") {
		t.Errorf("antigravity-cli mode should not modify App config: %s", string(rawUntouched))
	}

	// 4. Guarded failure: malformed App config.json is refused and never overwritten
	malformedCfg := filepath.Join(t.TempDir(), "malformed.json")
	_ = os.WriteFile(malformedCfg, []byte(`{invalid-json`), 0600)
	if _, err := Apply(ApplyOptions{
		Harness:       "antigravity-app",
		AppConfigPath: malformedCfg,
		HomeDir:       homeDir,
		NoMCP:         true,
		NoPlugins:     true,
	}); err == nil {
		t.Errorf("expected error when App config.json is malformed")
	}
	rawStillBad, _ := os.ReadFile(malformedCfg)
	if string(rawStillBad) != `{invalid-json` {
		t.Errorf("malformed config.json must not be overwritten")
	}

	// 5. Guarded failure: unsupported harness
	if _, err := Apply(ApplyOptions{Harness: "not-a-harness", HomeDir: homeDir}); err == nil {
		t.Errorf("expected error for unsupported harness")
	}
}

func TestApplySyncsCustomAgentsFromPortableRoles(t *testing.T) {
	tempDir := t.TempDir()
	homeDir := filepath.Join(tempDir, "home")
	geminiDir := filepath.Join(homeDir, ".gemini")
	pluginsDir := filepath.Join(geminiDir, "config", "plugins")
	rolesSrc := filepath.Join(tempDir, "roles_src")
	if err := os.MkdirAll(rolesSrc, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rolesSrc, "code-worker.md"), []byte("# Code Worker\nDo focused work.\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rolesSrc, "codebase-scout.md"), []byte("# Scout\nRead-only mapping.\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// 1. Dry-run reports rendered agents without creating files
	dryRes, err := Apply(ApplyOptions{
		SettingsPath: filepath.Join(geminiDir, "antigravity-cli", "settings.json"),
		GeminiDir:    geminiDir,
		PluginsDir:   pluginsDir,
		RolesSrcDir:  rolesSrc,
		HomeDir:      homeDir,
		NoMCP:        true,
		DryRun:       true,
	})
	if err != nil {
		t.Fatalf("dry-run Apply failed: %v", err)
	}
	if len(dryRes.RenderedAgents) != 2 {
		t.Errorf("expected 2 rendered agents in dry-run, got %v", dryRes.RenderedAgents)
	}
	if _, err := os.Stat(filepath.Join(pluginsDir, "autonomous-orchestrator", "agents", "code-worker.md")); !os.IsNotExist(err) {
		t.Errorf("dry-run must not write Custom Agent files")
	}

	// 2. Real Apply writes rendered Custom Agent files with Antigravity YAML frontmatter
	res, err := Apply(ApplyOptions{
		SettingsPath: filepath.Join(geminiDir, "antigravity-cli", "settings.json"),
		GeminiDir:    geminiDir,
		PluginsDir:   pluginsDir,
		RolesSrcDir:  rolesSrc,
		HomeDir:      homeDir,
		NoMCP:        true,
	})
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	if len(res.RenderedAgents) != 2 {
		t.Errorf("expected 2 rendered agents, got %v", res.RenderedAgents)
	}

	cwPath := filepath.Join(pluginsDir, "autonomous-orchestrator", "agents", "code-worker.md")
	cwBytes, err := os.ReadFile(cwPath)
	if err != nil {
		t.Fatalf("expected rendered code-worker.md at %s: %v", cwPath, err)
	}
	cwText := string(cwBytes)
	for _, want := range []string{"name: code-worker", "model: flash", "subagent: true", "# Code Worker"} {
		if !strings.Contains(cwText, want) {
			t.Errorf("expected %q in rendered Custom Agent:\n%s", want, cwText)
		}
	}
}

func TestApplyDefaultEmbeddedSelfContained(t *testing.T) {
	t.Setenv("AGENTKIT_DATA_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")

	// Run from an empty working directory to prove zero CWD / ~/Projects/agentkit coupling
	emptyCWD := t.TempDir()
	origCWD, _ := os.Getwd()
	if err := os.Chdir(emptyCWD); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(origCWD) }()

	tempDir := t.TempDir()
	homeDir := filepath.Join(tempDir, "home")
	geminiDir := filepath.Join(homeDir, ".gemini")
	expectedDataDir := filepath.Join(homeDir, ".local", "share", "agentkit")

	res, err := Apply(ApplyOptions{
		GeminiDir: geminiDir,
		HomeDir:   homeDir,
		NoMCP:     true,
	})
	if err != nil {
		t.Fatalf("embedded Apply failed: %v", err)
	}
	if res.DataDir != expectedDataDir {
		t.Errorf("DataDir = %q, want %q", res.DataDir, expectedDataDir)
	}

	// Verify materialized assets inside DataDir
	for _, rel := range []string{
		filepath.Join("rules", "AGENTS.md"),
		filepath.Join("plugins", "autonomous-orchestrator", "plugin.json"),
		filepath.Join("plugins", "quota-guardian", "plugin.json"),
		filepath.Join("plugins", "wake-lock", "plugin.json"),
		filepath.Join("roles", "code-worker.md"),
		filepath.Join("skills", "timeseries-ml", "SKILL.md"),
		filepath.Join("tools", "design_panel_consensus.py"),
		filepath.Join("adapters", "antigravity"),
	} {
		if _, err := os.Stat(filepath.Join(expectedDataDir, rel)); err != nil {
			t.Errorf("expected materialized asset %s: %v", rel, err)
		}
	}

	// Verify directives symlinks point to <dataDir>/rules/AGENTS.md
	wantDirectives := filepath.Join(expectedDataDir, "rules", "AGENTS.md")
	for _, linkName := range []string{"AGENTS.md", "GEMINI.md"} {
		target, err := os.Readlink(filepath.Join(geminiDir, linkName))
		if err != nil || target != wantDirectives {
			t.Errorf("%s symlink = (%q, %v), want %q", linkName, target, err, wantDirectives)
		}
	}

	// Verify deployed plugin script has +x permission
	scriptInfo, err := os.Stat(filepath.Join(geminiDir, "config", "plugins", "autonomous-orchestrator", "scripts", "guard-subagent-delegation.sh"))
	if err != nil {
		t.Errorf("deployed plugin script missing: %v", err)
	} else if scriptInfo.Mode()&0111 == 0 {
		t.Errorf("deployed plugin script not executable: %v", scriptInfo.Mode())
	}

	// Verify rendered Custom Agent synced
	if _, err := os.Stat(filepath.Join(geminiDir, "config", "plugins", "autonomous-orchestrator", "agents", "code-worker.md")); err != nil {
		t.Errorf("expected rendered Custom Agent code-worker.md: %v", err)
	}

	// Verify skills.json points to <dataDir>/skills
	skillsBytes, err := os.ReadFile(filepath.Join(geminiDir, "config", "skills.json"))
	if err != nil {
		t.Fatalf("read skills.json failed: %v", err)
	}
	wantSkills := filepath.Join(expectedDataDir, "skills")
	if !strings.Contains(string(skillsBytes), wantSkills) {
		t.Errorf("skills.json missing %q: %s", wantSkills, string(skillsBytes))
	}
}

func TestApplySkillsRegistryReplacesLegacyRepoPath(t *testing.T) {
	tempDir := t.TempDir()
	homeDir := filepath.Join(tempDir, "home")
	geminiDir := filepath.Join(homeDir, ".gemini")
	dataDir := filepath.Join(tempDir, "managed-data")
	skillsPath := filepath.Join(geminiDir, "config", "skills.json")

	_ = os.MkdirAll(filepath.Dir(skillsPath), 0755)
	legacyPath := filepath.Join(homeDir, "Projects", "agentkit", "project", "skills")
	customPath := filepath.Join(homeDir, "my-custom-skills")
	seed := map[string]interface{}{
		"entries": []interface{}{
			map[string]interface{}{"path": legacyPath},
			map[string]interface{}{"path": customPath, "enabled": true},
		},
	}
	seedBytes, _ := json.MarshalIndent(seed, "", "  ")
	if err := os.WriteFile(skillsPath, seedBytes, 0644); err != nil {
		t.Fatal(err)
	}

	_, err := Apply(ApplyOptions{
		GeminiDir: geminiDir,
		HomeDir:   homeDir,
		DataDir:   dataDir,
		NoMCP:     true,
		NoPlugins: true,
	})
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}

	updatedBytes, err := os.ReadFile(skillsPath)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]interface{}
	if err := json.Unmarshal(updatedBytes, &parsed); err != nil {
		t.Fatal(err)
	}
	entries := parsed["entries"].([]interface{})
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries in skills.json, got %d: %s", len(entries), string(updatedBytes))
	}
	if entries[0].(map[string]interface{})["path"] != filepath.Join(dataDir, "skills") {
		t.Errorf("expected legacy path replaced by %s, got %v", filepath.Join(dataDir, "skills"), entries[0])
	}
	customEntry := entries[1].(map[string]interface{})
	if customEntry["path"] != customPath || customEntry["enabled"] != true {
		t.Errorf("custom skills entry was not preserved: %v", customEntry)
	}
}

func TestApplyEmbeddedDryRunCreatesNothing(t *testing.T) {
	tempDir := t.TempDir()
	homeDir := filepath.Join(tempDir, "home")
	geminiDir := filepath.Join(homeDir, ".gemini")
	dataDir := filepath.Join(tempDir, "dry-data")

	res, err := Apply(ApplyOptions{
		GeminiDir: geminiDir,
		HomeDir:   homeDir,
		DataDir:   dataDir,
		DryRun:    true,
		NoMCP:     true,
	})
	if err != nil {
		t.Fatalf("dry-run Apply failed: %v", err)
	}
	if len(res.RenderedAgents) == 0 {
		t.Errorf("expected RenderedAgents populated in dry-run")
	}
	if _, err := os.Stat(dataDir); !os.IsNotExist(err) {
		t.Errorf("dry-run must not create dataDir %s", dataDir)
	}
	if _, err := os.Stat(geminiDir); !os.IsNotExist(err) {
		t.Errorf("dry-run must not create geminiDir %s", geminiDir)
	}
}

func TestApplyFromSourceAndGuardedFailures(t *testing.T) {
	tempDir := t.TempDir()
	homeDir := filepath.Join(tempDir, "home")
	geminiDir := filepath.Join(homeDir, ".gemini")
	dataDir := filepath.Join(tempDir, "unused-data")
	localRepo := filepath.Join(tempDir, "local-repo")

	// Seed local repo tree
	_ = os.MkdirAll(filepath.Join(localRepo, "harness", "rules"), 0755)
	_ = os.WriteFile(filepath.Join(localRepo, "harness", "rules", "AGENTS.md"), []byte("# Local Repo Rules"), 0644)
	_ = os.MkdirAll(filepath.Join(localRepo, "harness", "plugins", "local-plug"), 0755)
	_ = os.WriteFile(filepath.Join(localRepo, "harness", "plugins", "local-plug", "plugin.json"), []byte(`{"name":"local-plug"}`), 0644)
	_ = os.MkdirAll(filepath.Join(localRepo, "harness", "roles"), 0755)
	_ = os.WriteFile(filepath.Join(localRepo, "harness", "roles", "code-worker.md"), []byte("# Local Code Worker"), 0644)
	_ = os.MkdirAll(filepath.Join(localRepo, "project", "skills", "custom-skill"), 0755)
	_ = os.WriteFile(filepath.Join(localRepo, "project", "skills", "custom-skill", "SKILL.md"), []byte("# Skill"), 0644)

	res, err := Apply(ApplyOptions{
		GeminiDir: geminiDir,
		HomeDir:   homeDir,
		DataDir:   dataDir,
		SourceDir: localRepo,
		NoMCP:     true,
	})
	if err != nil {
		t.Fatalf("SourceDir Apply failed: %v", err)
	}
	if res.DataDir != "" {
		t.Errorf("expected empty DataDir in source mode, got %q", res.DataDir)
	}
	if _, err := os.Stat(dataDir); !os.IsNotExist(err) {
		t.Errorf("source mode must not materialize dataDir")
	}

	target, err := os.Readlink(filepath.Join(geminiDir, "AGENTS.md"))
	wantRule := filepath.Join(localRepo, "harness", "rules", "AGENTS.md")
	if err != nil || target != wantRule {
		t.Errorf("AGENTS.md symlink = (%q, %v), want %q", target, err, wantRule)
	}
	if _, err := os.Stat(filepath.Join(geminiDir, "config", "plugins", "local-plug", "plugin.json")); err != nil {
		t.Errorf("expected local-plug deployed: %v", err)
	}

	// Guarded failure: non-existent --source-dir
	if _, err := Apply(ApplyOptions{
		HomeDir:   homeDir,
		SourceDir: filepath.Join(tempDir, "missing-source"),
	}); err == nil {
		t.Errorf("expected error for missing SourceDir")
	}

	// Guarded failure: --from-source with no CWD repo and no ~/Projects/agentkit
	emptyCWD := t.TempDir()
	origCWD, _ := os.Getwd()
	_ = os.Chdir(emptyCWD)
	defer func() { _ = os.Chdir(origCWD) }()

	if _, err := Apply(ApplyOptions{
		HomeDir:    homeDir,
		FromSource: true,
	}); err == nil {
		t.Errorf("expected error when --from-source cannot find local repo")
	}
}

func TestApplyDesignkitBridgeAndSafeDegrade(t *testing.T) {
	// 1. Safe degrade: when ~/Projects/designkit/skills is absent, skills.json must not include it
	absentHome := filepath.Join(t.TempDir(), "home-absent")
	absentGemini := filepath.Join(absentHome, ".gemini")
	absentData := filepath.Join(t.TempDir(), "data-absent")
	absentSettings := filepath.Join(absentGemini, "antigravity-cli", "settings.json")

	if _, err := Apply(ApplyOptions{
		SettingsPath: absentSettings,
		GeminiDir:    absentGemini,
		HomeDir:      absentHome,
		DataDir:      absentData,
		NoMCP:        true,
	}); err != nil {
		t.Fatalf("Apply (absent designkit) failed: %v", err)
	}
	absentSkillsBytes, err := os.ReadFile(filepath.Join(absentGemini, "config", "skills.json"))
	if err != nil {
		t.Fatalf("read skills.json failed: %v", err)
	}
	if strings.Contains(string(absentSkillsBytes), "designkit") {
		t.Errorf("skills.json should not register missing designkit/skills path: %s", string(absentSkillsBytes))
	}

	// 2. Present designkit/skills: trustedWorkspaces, command(designkit), and idempotent skills.json registration
	homeDir := filepath.Join(t.TempDir(), "home-present")
	geminiDir := filepath.Join(homeDir, ".gemini")
	dataDir := filepath.Join(t.TempDir(), "data-present")
	settingsFile := filepath.Join(geminiDir, "antigravity-cli", "settings.json")
	dkSkills := filepath.Join(homeDir, "Projects", "designkit", "skills")
	if err := os.MkdirAll(filepath.Join(dkSkills, "designkit"), 0755); err != nil {
		t.Fatalf("mkdir designkit skills failed: %v", err)
	}
	_ = os.WriteFile(filepath.Join(dkSkills, "designkit", "SKILL.md"), []byte("# designkit"), 0644)

	opts := ApplyOptions{
		SettingsPath: settingsFile,
		GeminiDir:    geminiDir,
		HomeDir:      homeDir,
		DataDir:      dataDir,
		NoMCP:        true,
	}
	// Run twice to verify idempotency
	for i := 0; i < 2; i++ {
		if _, err := Apply(opts); err != nil {
			t.Fatalf("Apply run %d failed: %v", i+1, err)
		}
	}

	settingsBytes, err := os.ReadFile(settingsFile)
	if err != nil {
		t.Fatalf("read settings failed: %v", err)
	}
	if !strings.Contains(string(settingsBytes), filepath.Join(homeDir, "Projects", "designkit")) {
		t.Errorf("expected designkit path in trustedWorkspaces / permissions: %s", string(settingsBytes))
	}
	if !strings.Contains(string(settingsBytes), "command(designkit)") {
		t.Errorf("expected command(designkit) in permissions.allow: %s", string(settingsBytes))
	}

	skillsBytes, err := os.ReadFile(filepath.Join(geminiDir, "config", "skills.json"))
	if err != nil {
		t.Fatalf("read skills.json failed: %v", err)
	}
	var skillsObj map[string]interface{}
	if err := json.Unmarshal(skillsBytes, &skillsObj); err != nil {
		t.Fatalf("parse skills.json: %v", err)
	}
	entries := skillsObj["entries"].([]interface{})
	count := 0
	for _, e := range entries {
		if em, ok := e.(map[string]interface{}); ok {
			if p, _ := em["path"].(string); filepath.Clean(p) == filepath.Clean(dkSkills) {
				count++
			}
		}
	}
	if count != 1 {
		t.Errorf("expected designkit skills registered exactly once, got %d in %s", count, string(skillsBytes))
	}
}
