package audit

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Cooper-Wallace/agentkit/cli/internal/appconfig"
	"github.com/Cooper-Wallace/agentkit/cli/internal/apply"
	"github.com/Cooper-Wallace/agentkit/cli/internal/catalog"
)

// AuditCheck represents a single compliance check.
type AuditCheck struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Status      string `json:"status"` // "pass", "fail", "warn", "info"
	Message     string `json:"message"`
	Passed      bool   `json:"passed"`
}

// AuditResult summarizes all compliance check results.
type AuditResult struct {
	Harness         string       `json:"harness"`
	SettingsPath    string       `json:"settings_path,omitempty"`
	AppConfigPath   string       `json:"app_config_path,omitempty"`
	TotalChecks     int          `json:"total_checks"`
	PassedChecks    int          `json:"passed_checks"`
	ComplianceScore int          `json:"compliance_score"`
	Compliant       bool         `json:"compliant"`
	Checks          []AuditCheck `json:"checks"`
}

// MaxProjectAgentsLines defines the maximum allowed line count for a project's AGENTS.md before warning.
const MaxProjectAgentsLines = 120

// AuditOptions provides flags and path overrides for the audit command.
type AuditOptions struct {
	Harness             string
	SettingsPath        string
	AppConfigPath       string
	MCPPath             string
	GeminiDir           string
	OrchestrationPath   string
	PluginsDir          string
	GlobalDirectivesDir string
	ProjectSkillsDir    string
	DataDir             string
	FromSource          bool
	SourceDir           string
	ProjectDir          string
	HomeDir             string
	JSON                bool
	Fix                 bool
	Verbose             bool
}

// Run performs Antigravity CLI and/or Antigravity App compliance checks.
func Run(opts AuditOptions) (*AuditResult, error) {
	harness, err := appconfig.NormalizeHarness(opts.Harness)
	if err != nil {
		return nil, err
	}

	homeDir := opts.HomeDir
	if homeDir == "" {
		if h, err := os.UserHomeDir(); err == nil {
			homeDir = h
		}
	}

	geminiDir := opts.GeminiDir
	if geminiDir == "" {
		geminiDir = filepath.Join(homeDir, ".gemini")
	}

	settingsPath := opts.SettingsPath
	if settingsPath == "" {
		settingsPath = appconfig.DefaultCLISettingsPath(geminiDir)
	}

	appConfigPath := opts.AppConfigPath
	if appConfigPath == "" {
		appConfigPath = appconfig.DefaultAppConfigPath(geminiDir)
	}

	targetCLI := appconfig.TargetsCLI(harness)
	targetApp := appconfig.ShouldTargetApp(harness, appConfigPath, opts.AppConfigPath != "")

	mcpPath := opts.MCPPath
	if mcpPath == "" {
		mcpPath = filepath.Join(geminiDir, "config", "mcp_config.json")
	}

	pluginsDir := opts.PluginsDir
	if pluginsDir == "" {
		pluginsDir = filepath.Join(geminiDir, "config", "plugins")
	}

	orchPath := opts.OrchestrationPath
	if orchPath == "" {
		orchPath = filepath.Join(geminiDir, "config", "orchestration.json")
	}

	skillsPath := filepath.Join(geminiDir, "config", "skills.json")

	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir == "" {
		dataDir = appconfig.DefaultDataDir(homeDir)
	}
	sourceMode := opts.FromSource || strings.TrimSpace(opts.SourceDir) != ""
	sourceDir, err := appconfig.ResolveSourceDir(opts.FromSource, opts.SourceDir, homeDir)
	if err != nil {
		return nil, err
	}

	projectSkillsDir := opts.ProjectSkillsDir
	if projectSkillsDir == "" {
		if sourceMode {
			projectSkillsDir = filepath.Join(sourceDir, "project", "skills")
		} else {
			projectSkillsDir = filepath.Join(dataDir, "skills")
		}
	}
	projectSkillsDir = filepath.Clean(projectSkillsDir)

	permCat, err := catalog.LoadEmbeddedPermissions()
	if err != nil {
		return nil, fmt.Errorf("load permissions catalog: %w", err)
	}
	standardPermissions := catalog.GetFlatStandardPermissions(permCat, homeDir)
	standardDenyPermissions := catalog.GetFlatStandardDenyPermissions(permCat, homeDir)
	stdPermSet := make(map[string]bool)
	for _, p := range standardPermissions {
		stdPermSet[p] = true
	}

	mcpCat, _ := catalog.LoadEmbeddedMCP()
	profilesCat, _ := catalog.LoadEmbeddedProfiles()

	// Load user CLI settings if targeting CLI
	var userSettings map[string]interface{}
	settingsExists := false
	userAllowSet := make(map[string]bool)
	userDenySet := make(map[string]bool)
	if targetCLI {
		if data, err := os.ReadFile(settingsPath); err == nil {
			if err := json.Unmarshal(data, &userSettings); err == nil {
				settingsExists = true
			}
		}
		if settingsExists {
			if pMap, ok := userSettings["permissions"].(map[string]interface{}); ok {
				if allowList, ok := pMap["allow"].([]interface{}); ok {
					for _, item := range allowList {
						if s, ok := item.(string); ok {
							userAllowSet[s] = true
						}
					}
				}
				if denyList, ok := pMap["deny"].([]interface{}); ok {
					for _, item := range denyList {
						if s, ok := item.(string); ok {
							userDenySet[s] = true
						}
					}
				}
			}
		}
	}

	expectedVaultPaths := map[string]bool{
		filepath.Join(homeDir, "Documents", "AgentVault"): true,
		filepath.Join(homeDir, "AgentVault"):              true,
	}
	for _, envVar := range []string{"AGENTKIT_VAULT_PATH", "AGENTKIT_AGENTVAULT_PATH"} {
		if v := os.Getenv(envVar); v != "" {
			expectedVaultPaths[v] = true
		}
	}
	agentkitPath := filepath.Join(homeDir, "Projects", "agentkit")
	repokitPath := filepath.Join(homeDir, "Projects", "repokit")

	var checks []AuditCheck
	passedCount := 0
	nextID := 1

	addCheck := func(name, desc, status, msg string, passed bool) {
		checks = append(checks, AuditCheck{
			ID:          nextID,
			Name:        name,
			Description: desc,
			Status:      status,
			Message:     msg,
			Passed:      passed,
		})
		nextID++
		if passed {
			passedCount++
		}
	}

	if targetCLI {
		// 1. Settings File Existence Check
		if settingsExists {
			addCheck("settings_file_exists", "Settings file exists", "pass",
				fmt.Sprintf("Settings file exists (%s)", settingsPath), true)
		} else {
			addCheck("settings_file_exists", "Settings file exists", "fail",
				fmt.Sprintf("Settings file missing (%s)", settingsPath), false)
		}

		// 2. Permissions Allow List
		var missingPerms []string
		var activePerms []string
		for _, p := range standardPermissions {
			if userAllowSet[p] {
				activePerms = append(activePerms, p)
			} else {
				missingPerms = append(missingPerms, p)
			}
		}
		if len(missingPerms) == 0 {
			addCheck("standard_permissions_active", "Standard permissions active", "pass",
				fmt.Sprintf("Standard Permissions: All %d pre-approved permissions active (%d/%d active)",
					len(standardPermissions), len(activePerms), len(standardPermissions)), true)
		} else {
			addCheck("standard_permissions_active", "Standard permissions active", "fail",
				fmt.Sprintf("Standard Permissions: %d of %d permissions missing (%d/%d active)",
					len(missingPerms), len(standardPermissions), len(activePerms), len(standardPermissions)), false)
		}

		// 2b. Standard Deny Guardrails
		if len(standardDenyPermissions) > 0 {
			var missingDeny []string
			activeDeny := 0
			for _, p := range standardDenyPermissions {
				if userDenySet[p] {
					activeDeny++
				} else {
					missingDeny = append(missingDeny, p)
				}
			}
			if len(missingDeny) == 0 {
				addCheck("standard_deny_permissions_active", "Standard deny guardrails active", "pass",
					fmt.Sprintf("Standard Deny Guardrails: All %d safety deny rules active (%d/%d active)",
						len(standardDenyPermissions), activeDeny, len(standardDenyPermissions)), true)
			} else {
				addCheck("standard_deny_permissions_active", "Standard deny guardrails active", "fail",
					fmt.Sprintf("Standard Deny Guardrails: %d of %d safety deny rules missing (%d/%d active)",
						len(missingDeny), len(standardDenyPermissions), activeDeny, len(standardDenyPermissions)), false)
			}
		}
	}

	// Global Agent Directives Check
	directivesDir := opts.GlobalDirectivesDir
	if directivesDir == "" {
		directivesDir = geminiDir
	}
	globalAgents := filepath.Join(directivesDir, "AGENTS.md")
	globalGemini := filepath.Join(directivesDir, "GEMINI.md")
	if fileExists(globalAgents) || fileExists(globalGemini) {
		targetFound := globalAgents
		if !fileExists(globalAgents) {
			targetFound = globalGemini
		}
		addCheck("global_directives_installed", "Global agent directives installed", "pass",
			fmt.Sprintf("Global Agent Directives installed (%s)", targetFound), true)
	} else {
		addCheck("global_directives_installed", "Global agent directives installed", "fail",
			fmt.Sprintf("Global Agent Directives missing (%s)", globalAgents), false)
	}

	if targetCLI {
		// Non-workspace access setting
		if userSettings != nil && userSettings["allowNonWorkspaceAccess"] == true {
			addCheck("workspace_boundary_enabled", "Workspace boundary setting", "pass",
				"Workspace Boundary: 'allowNonWorkspaceAccess' enabled", true)
		} else {
			addCheck("workspace_boundary_enabled", "Workspace boundary setting", "warn",
				"Workspace Boundary: 'allowNonWorkspaceAccess' not explicitly enabled", false)
		}

		// Trusted Workspaces Check
		var userWorkspaces []string
		if userSettings != nil {
			if wsList, ok := userSettings["trustedWorkspaces"].([]interface{}); ok {
				for _, item := range wsList {
					if s, ok := item.(string); ok {
						userWorkspaces = append(userWorkspaces, s)
					}
				}
			}
		}

		hasVault := false
		hasAgentkit := false
		hasRepokit := false
		for _, ws := range userWorkspaces {
			if expectedVaultPaths[ws] {
				hasVault = true
			}
			if ws == agentkitPath {
				hasAgentkit = true
			}
			if ws == repokitPath {
				hasRepokit = true
			}
		}

		if hasVault && hasAgentkit && hasRepokit {
			addCheck("trusted_workspaces_whitelisted", "Trusted workspaces whitelisted", "pass",
				"Trusted Workspaces: AgentVault, agentkit, and repokit whitelisted", true)
		} else {
			var missingWS []string
			if !hasVault {
				missingWS = append(missingWS, fmt.Sprintf("AgentVault (%s)", filepath.Join(homeDir, "Documents", "AgentVault")))
			}
			if !hasAgentkit {
				missingWS = append(missingWS, fmt.Sprintf("agentkit (%s)", agentkitPath))
			}
			if !hasRepokit {
				missingWS = append(missingWS, fmt.Sprintf("repokit (%s)", repokitPath))
			}
			addCheck("trusted_workspaces_whitelisted", "Trusted workspaces whitelisted", "warn",
				fmt.Sprintf("Trusted Workspaces: Required workspace path(s) missing from trustedWorkspaces (%s)",
					strings.Join(missingWS, ", ")), false)
		}

		// Native File Access Permissions Check
		hasReadVault := false
		for vPath := range expectedVaultPaths {
			if userAllowSet[fmt.Sprintf("read_file(%s)", vPath)] {
				hasReadVault = true
				break
			}
		}
		hasReadAgentkit := userAllowSet[fmt.Sprintf("read_file(%s)", agentkitPath)]
		hasReadRepokit := userAllowSet[fmt.Sprintf("read_file(%s)", repokitPath)]

		if hasReadVault && hasReadAgentkit && hasReadRepokit {
			addCheck("native_file_access_active", "Native file access permissions active", "pass",
				"Native File Access: AgentVault, agentkit, and repokit read permissions active", true)
		} else {
			var missingFP []string
			if !hasReadVault {
				missingFP = append(missingFP, fmt.Sprintf("AgentVault (read_file(%s))", filepath.Join(homeDir, "Documents", "AgentVault")))
			}
			if !hasReadAgentkit {
				missingFP = append(missingFP, fmt.Sprintf("agentkit (read_file(%s))", agentkitPath))
			}
			if !hasReadRepokit {
				missingFP = append(missingFP, fmt.Sprintf("repokit (read_file(%s))", repokitPath))
			}
			addCheck("native_file_access_active", "Native file access permissions active", "warn",
				fmt.Sprintf("Native File Access: Required read_file permission(s) missing from permissions.allow (%s)",
					strings.Join(missingFP, ", ")), false)
		}

		// Color Scheme Check (Always passes, informational if not dark)
		if userSettings != nil && userSettings["colorScheme"] == "dark" {
			addCheck("ui_theme_configured", "UI Theme configured", "pass",
				"UI Theme: 'colorScheme' set to 'dark'", true)
		} else {
			scheme := "not set"
			if userSettings != nil && userSettings["colorScheme"] != nil {
				scheme = fmt.Sprintf("%v", userSettings["colorScheme"])
			}
			addCheck("ui_theme_configured", "UI Theme configured", "info",
				fmt.Sprintf("UI Theme: 'colorScheme' is '%s'", scheme), true)
		}
	}

	// PATH verification for ~/.local/bin
	localBin := filepath.Join(homeDir, ".local", "bin")
	currentPath := os.Getenv("PATH")
	if strings.Contains(":"+currentPath+":", ":"+localBin+":") {
		addCheck("env_path_includes_local_bin", "Environment PATH includes local bin", "pass",
			fmt.Sprintf("Environment PATH includes %s", localBin), true)
	} else {
		addCheck("env_path_includes_local_bin", "Environment PATH includes local bin", "warn",
			fmt.Sprintf("Environment PATH missing %s", localBin), false)
	}

	// MCP Server Standards Check
	stdMCPServers := []string{"github", "fetch", "repomix"}
	if mcpCat != nil && len(mcpCat.MCPServers) > 0 {
		stdMCPServers = nil
		for s := range mcpCat.MCPServers {
			stdMCPServers = append(stdMCPServers, s)
		}
	}

	var configuredMCPServers map[string]bool
	if mcpData, err := os.ReadFile(mcpPath); err == nil {
		var userMCP map[string]interface{}
		if err := json.Unmarshal(mcpData, &userMCP); err == nil {
			if srvMap, ok := userMCP["mcpServers"].(map[string]interface{}); ok {
				configuredMCPServers = make(map[string]bool)
				for s := range srvMap {
					configuredMCPServers[s] = true
				}
			}
		}
	}

	var missingMCP []string
	for _, s := range stdMCPServers {
		if !configuredMCPServers[s] {
			missingMCP = append(missingMCP, s)
		}
	}

	if len(missingMCP) == 0 {
		addCheck("mcp_configuration_compliant", "MCP configuration compliant", "pass",
			fmt.Sprintf("MCP Configuration: All %d standard servers configured (%s)", len(stdMCPServers), mcpPath), true)
	} else {
		addCheck("mcp_configuration_compliant", "MCP configuration compliant", "fail",
			fmt.Sprintf("MCP Configuration: %d of %d standard servers missing (%s)",
				len(missingMCP), len(stdMCPServers), strings.Join(missingMCP, ", ")), false)
	}

	// Standard Plugins Audit
	for _, pName := range appconfig.StandardPlugins {
		targetPlugin := filepath.Join(pluginsDir, pName)
		manifest := filepath.Join(targetPlugin, "plugin.json")
		if fileExists(manifest) {
			scriptsDir := filepath.Join(targetPlugin, "scripts")
			allExec := true
			if entries, err := os.ReadDir(scriptsDir); err == nil {
				for _, e := range entries {
					if !e.IsDir() {
						info, err := e.Info()
						if err == nil && info.Mode()&0111 == 0 {
							allExec = false
						}
					}
				}
			}
			if allExec {
				addCheck(fmt.Sprintf("plugin_%s_installed", strings.ReplaceAll(pName, "-", "_")),
					fmt.Sprintf("Plugin '%s' installed and operational", pName), "pass",
					fmt.Sprintf("Plugin '%s' installed and operational (%s)", pName, targetPlugin), true)
			} else {
				addCheck(fmt.Sprintf("plugin_%s_installed", strings.ReplaceAll(pName, "-", "_")),
					fmt.Sprintf("Plugin '%s' installed and operational", pName), "warn",
					fmt.Sprintf("Plugin '%s' scripts missing executable permission (+x)", pName), true)
			}
		} else {
			addCheck(fmt.Sprintf("plugin_%s_installed", strings.ReplaceAll(pName, "-", "_")),
				fmt.Sprintf("Plugin '%s' installed and operational", pName), "fail",
				fmt.Sprintf("Plugin '%s' missing (%s)", pName, targetPlugin), false)
		}
	}

	// Orchestration Profile Audit
	var configuredProfile string
	if userSettings != nil {
		if p, ok := userSettings["orchestrationProfile"].(string); ok && p != "" {
			configuredProfile = p
		} else if oMap, ok := userSettings["orchestration"].(map[string]interface{}); ok {
			if p, ok := oMap["profile"].(string); ok && p != "" {
				configuredProfile = p
			}
		}
	}
	if configuredProfile == "" && fileExists(orchPath) {
		if oData, err := os.ReadFile(orchPath); err == nil {
			var oMap map[string]interface{}
			if err := json.Unmarshal(oData, &oMap); err == nil {
				if p, ok := oMap["active_profile"].(string); ok && p != "" {
					configuredProfile = p
				}
			}
		}
	}

	if configuredProfile != "" {
		profDesc := configuredProfile
		if profilesCat != nil {
			if pInfo, ok := profilesCat.Profiles[configuredProfile]; ok && pInfo.Description != "" {
				profDesc = pInfo.Description
			}
		}
		addCheck("orchestration_profile_recorded", "Orchestration profile recorded", "pass",
			fmt.Sprintf("Orchestration Profile: '%s' active (%s)", configuredProfile, profDesc), true)
	} else {
		addCheck("orchestration_profile_recorded", "Orchestration profile recorded", "warn",
			"Orchestration Profile: No profile explicitly recorded (default fallback: carbon-flash)", false)
	}

	// Global Skills Registry Audit
	skillsConfigured := false
	if fileExists(skillsPath) {
		if sData, err := os.ReadFile(skillsPath); err == nil {
			var sMap map[string]interface{}
			if err := json.Unmarshal(sData, &sMap); err == nil {
				if entries, ok := sMap["entries"].([]interface{}); ok {
					for _, e := range entries {
						if em, ok := e.(map[string]interface{}); ok {
							if p, ok := em["path"].(string); ok && filepath.Clean(p) == projectSkillsDir {
								skillsConfigured = true
								break
							}
						}
					}
				}
			}
		}
	}

	if skillsConfigured {
		addCheck("global_skills_registry_configured", "Global skills registry configured", "pass",
			fmt.Sprintf("Global Skills Registry: configured (%s)", skillsPath), true)
	} else {
		addCheck("global_skills_registry_configured", "Global skills registry configured", "fail",
			fmt.Sprintf("Global Skills Registry: project skills missing from %s", skillsPath), false)
	}

	// Antigravity App Governance Checks (when targeting App)
	if targetApp {
		appCfg, appExists, appErr := appconfig.ReadConfig(appConfigPath)
		switch {
		case appErr != nil:
			addCheck("app_config_exists", "Antigravity App config readable and valid", "fail",
				fmt.Sprintf("Antigravity App Config: %v", appErr), false)
		case !appExists:
			addCheck("app_config_exists", "Antigravity App config readable and valid", "fail",
				fmt.Sprintf("Antigravity App Config missing (%s)", appConfigPath), false)
		default:
			addCheck("app_config_exists", "Antigravity App config readable and valid", "pass",
				fmt.Sprintf("Antigravity App Config exists (%s)", appConfigPath), true)
		}

		appAllowSet := appconfig.ExtractGlobalAllowSet(appCfg)

		var appMissingPerms []string
		var appActivePerms []string
		for _, p := range standardPermissions {
			if appAllowSet[p] {
				appActivePerms = append(appActivePerms, p)
			} else {
				appMissingPerms = append(appMissingPerms, p)
			}
		}
		if appErr == nil && appExists && len(appMissingPerms) == 0 {
			addCheck("app_standard_permissions_active", "Antigravity App standard permissions active", "pass",
				fmt.Sprintf("App Standard Permissions: All %d pre-approved permissions active (%d/%d active)",
					len(standardPermissions), len(appActivePerms), len(standardPermissions)), true)
		} else {
			addCheck("app_standard_permissions_active", "Antigravity App standard permissions active", "fail",
				fmt.Sprintf("App Standard Permissions: %d of %d permissions missing (%d/%d active)",
					len(appMissingPerms), len(standardPermissions), len(appActivePerms), len(standardPermissions)), false)
		}

		if len(standardDenyPermissions) > 0 {
			appDenySet := appconfig.ExtractGlobalDenySet(appCfg)
			var appMissingDeny []string
			appActiveDeny := 0
			for _, p := range standardDenyPermissions {
				if appDenySet[p] {
					appActiveDeny++
				} else {
					appMissingDeny = append(appMissingDeny, p)
				}
			}
			if appErr == nil && appExists && len(appMissingDeny) == 0 {
				addCheck("app_standard_deny_permissions_active", "Antigravity App standard deny guardrails active", "pass",
					fmt.Sprintf("App Deny Guardrails: All %d safety deny rules active (%d/%d active)",
						len(standardDenyPermissions), appActiveDeny, len(standardDenyPermissions)), true)
			} else {
				addCheck("app_standard_deny_permissions_active", "Antigravity App standard deny guardrails active", "fail",
					fmt.Sprintf("App Deny Guardrails: %d of %d safety deny rules missing (%d/%d active)",
						len(appMissingDeny), len(standardDenyPermissions), appActiveDeny, len(standardDenyPermissions)), false)
			}
		}

		hasAppVault := false
		for vPath := range expectedVaultPaths {
			if appconfig.HasFileGrant(appAllowSet, "read_file", vPath, homeDir) &&
				appconfig.HasFileGrant(appAllowSet, "write_file", vPath, homeDir) {
				hasAppVault = true
				break
			}
		}
		hasAppAgentkit := appconfig.HasFileGrant(appAllowSet, "read_file", agentkitPath, homeDir) &&
			appconfig.HasFileGrant(appAllowSet, "write_file", agentkitPath, homeDir)
		hasAppRepokit := appconfig.HasFileGrant(appAllowSet, "read_file", repokitPath, homeDir) &&
			appconfig.HasFileGrant(appAllowSet, "write_file", repokitPath, homeDir)

		if appErr == nil && appExists && hasAppVault && hasAppAgentkit && hasAppRepokit {
			addCheck("app_native_file_access_active", "Antigravity App workspace file grants active", "pass",
				"App Native File Access: AgentVault, agentkit, and repokit read/write grants active", true)
		} else {
			var missingAppFP []string
			if !hasAppVault {
				missingAppFP = append(missingAppFP, fmt.Sprintf("AgentVault (%s)", filepath.Join(homeDir, "Documents", "AgentVault")))
			}
			if !hasAppAgentkit {
				missingAppFP = append(missingAppFP, fmt.Sprintf("agentkit (%s)", agentkitPath))
			}
			if !hasAppRepokit {
				missingAppFP = append(missingAppFP, fmt.Sprintf("repokit (%s)", repokitPath))
			}
			addCheck("app_native_file_access_active", "Antigravity App workspace file grants active", "warn",
				fmt.Sprintf("App Native File Access: read_file/write_file grants missing in globalPermissionGrants.allow (%s)",
					strings.Join(missingAppFP, ", ")), false)
		}

		var disabledPlugins []string
		for _, pName := range appconfig.StandardPlugins {
			enabled, configured := appconfig.IsPluginEnabled(appCfg, pName)
			if !configured || !enabled {
				disabledPlugins = append(disabledPlugins, pName)
			}
		}
		if appErr == nil && appExists && len(disabledPlugins) == 0 {
			addCheck("app_plugins_enabled", "Antigravity App standard plugins enabled", "pass",
				"App Plugins: All 3 standard plugins enabled in config.json", true)
		} else {
			addCheck("app_plugins_enabled", "Antigravity App standard plugins enabled", "fail",
				fmt.Sprintf("App Plugins: %d standard plugin(s) not enabled in config.json (%s)",
					len(disabledPlugins), strings.Join(disabledPlugins, ", ")), false)
		}

		sandboxOn, sandboxExplicit := appconfig.TerminalSandboxEnabled(appCfg)
		if appErr == nil && appExists && sandboxOn {
			if sandboxExplicit {
				addCheck("app_terminal_sandbox_enabled", "Antigravity App terminal sandbox enabled", "pass",
					"App Terminal Sandbox: 'enableTerminalSandbox' enabled", true)
			} else {
				addCheck("app_terminal_sandbox_enabled", "Antigravity App terminal sandbox enabled", "info",
					"App Terminal Sandbox: enabled by default ('enableTerminalSandbox' unset)", true)
			}
		} else if appErr == nil && appExists {
			addCheck("app_terminal_sandbox_enabled", "Antigravity App terminal sandbox enabled", "warn",
				"App Terminal Sandbox: 'enableTerminalSandbox' is explicitly disabled", false)
		} else {
			addCheck("app_terminal_sandbox_enabled", "Antigravity App terminal sandbox enabled", "warn",
				"App Terminal Sandbox: unable to verify without valid config.json", false)
		}
	}

	// Optional Project Directives Progressive Disclosure Audit
	if strings.TrimSpace(opts.ProjectDir) != "" {
		check := CheckProjectDirectives(opts.ProjectDir)
		check.ID = nextID
		nextID++
		checks = append(checks, check)
		if check.Passed {
			passedCount++
		}
	}

	totalChecks := len(checks)
	score := 0
	if totalChecks > 0 {
		score = int((float64(passedCount) / float64(totalChecks)) * 100)
	}
	compliant := passedCount == totalChecks

	result := &AuditResult{
		Harness:         harness,
		TotalChecks:     totalChecks,
		PassedChecks:    passedCount,
		ComplianceScore: score,
		Compliant:       compliant,
		Checks:          checks,
	}
	if targetCLI {
		result.SettingsPath = settingsPath
	}
	if targetApp {
		result.AppConfigPath = appConfigPath
	}

	// If --fix was requested and not yet compliant, apply fixes and re-audit
	if opts.Fix && !compliant {
		directivesSrc := ""
		if resolved, err := filepath.EvalSymlinks(filepath.Join(geminiDir, "AGENTS.md")); err == nil && fileExists(resolved) {
			directivesSrc = resolved
		}
		applyOpts := apply.ApplyOptions{
			Harness:             harness,
			SettingsPath:        opts.SettingsPath,
			AppConfigPath:       opts.AppConfigPath,
			MCPPath:             mcpPath,
			GeminiDir:           geminiDir,
			OrchestrationPath:   orchPath,
			PluginsDir:          pluginsDir,
			ProjectSkillsDir:    opts.ProjectSkillsDir,
			DataDir:             opts.DataDir,
			FromSource:          opts.FromSource,
			SourceDir:           opts.SourceDir,
			HomeDir:             homeDir,
			GlobalDirectivesSrc: directivesSrc,
		}
		if _, err := apply.Apply(applyOpts); err == nil {
			// Re-run without fix to prevent loop
			optsNoFix := opts
			optsNoFix.Fix = false
			return Run(optsNoFix)
		}
	}

	return result, nil
}

// FormatAudit formats the AuditResult matching bin/agentkit audit terminal output.
func FormatAudit(res *AuditResult) string {
	var sb strings.Builder
	sb.WriteString("\nAuditing Google Antigravity Standards via agentkit\n")
	sb.WriteString(fmt.Sprintf("Harness: %s\n", res.Harness))
	if res.SettingsPath != "" {
		sb.WriteString(fmt.Sprintf("Target Settings: %s\n", res.SettingsPath))
	}
	if res.AppConfigPath != "" {
		sb.WriteString(fmt.Sprintf("Target App Config: %s\n", res.AppConfigPath))
	}

	for _, c := range res.Checks {
		var symbol string
		switch c.Status {
		case "pass":
			symbol = "✔"
		case "fail":
			symbol = "✖"
		case "warn":
			symbol = "⚠"
		case "info":
			symbol = "ℹ"
		default:
			symbol = "•"
		}
		sb.WriteString(fmt.Sprintf("  %s %s\n", symbol, c.Message))
	}

	sb.WriteString("\n" + strings.Repeat("─", 60) + "\n")
	if res.Compliant {
		sb.WriteString(fmt.Sprintf("[SUCCESS] Google Antigravity configuration is fully compliant! (%d/%d checks passed)\n",
			res.PassedChecks, res.TotalChecks))
	} else {
		sb.WriteString(fmt.Sprintf("[NON-COMPLIANT] Compliance score: %d%% (%d/%d checks passed).\n",
			res.ComplianceScore, res.PassedChecks, res.TotalChecks))
		sb.WriteString("Run agentkit apply to bring your workstation into compliance.\n")
	}

	return sb.String()
}

// CheckProjectDirectives audits a project directory's AGENTS.md (or GEMINI.md fallback)
// for existence and progressive disclosure line-count compliance.
func CheckProjectDirectives(projectDir string) AuditCheck {
	const (
		checkID   = 15
		checkName = "project_directives_progressive_disclosure"
		checkDesc = "Project agent directives follow progressive disclosure"
	)

	agentsPath := filepath.Join(projectDir, "AGENTS.md")
	geminiPath := filepath.Join(projectDir, "GEMINI.md")

	var targetPath string
	switch {
	case fileExists(agentsPath):
		targetPath = agentsPath
	case fileExists(geminiPath):
		targetPath = geminiPath
	default:
		return AuditCheck{
			ID:          checkID,
			Name:        checkName,
			Description: checkDesc,
			Status:      "fail",
			Message:     fmt.Sprintf("Project Directives: missing AGENTS.md or GEMINI.md in %s", projectDir),
			Passed:      false,
		}
	}

	data, err := os.ReadFile(targetPath)
	if err != nil {
		return AuditCheck{
			ID:          checkID,
			Name:        checkName,
			Description: checkDesc,
			Status:      "fail",
			Message:     fmt.Sprintf("Project Directives: failed to read %s (%v)", targetPath, err),
			Passed:      false,
		}
	}

	lineCount := countLines(string(data))
	if lineCount > MaxProjectAgentsLines {
		return AuditCheck{
			ID:          checkID,
			Name:        checkName,
			Description: checkDesc,
			Status:      "warn",
			Message: fmt.Sprintf("Project Directives: %s has %d lines (> %d max); adopt progressive disclosure (<= 80 lines target, <= %d max)",
				filepath.Base(targetPath), lineCount, MaxProjectAgentsLines, MaxProjectAgentsLines),
			Passed: false,
		}
	}

	return AuditCheck{
		ID:          checkID,
		Name:        checkName,
		Description: checkDesc,
		Status:      "pass",
		Message: fmt.Sprintf("Project Directives: %s has %d lines (<= %d max, progressive disclosure compliant)",
			filepath.Base(targetPath), lineCount, MaxProjectAgentsLines),
		Passed: true,
	}
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	n := strings.Count(s, "\n")
	if !strings.HasSuffix(s, "\n") {
		n++
	}
	return n
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
