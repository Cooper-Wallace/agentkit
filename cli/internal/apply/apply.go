package apply

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Cooper-Wallace/agentkit"
	"github.com/Cooper-Wallace/agentkit/cli/internal/appconfig"
	"github.com/Cooper-Wallace/agentkit/cli/internal/catalog"
)

// ApplyOptions holds flags and path overrides for apply.
type ApplyOptions struct {
	Harness             string
	SettingsPath        string
	AppConfigPath       string
	MCPPath             string
	GeminiDir           string
	OrchestrationPath   string
	PluginsDir          string
	PluginsSrcDir       string
	RolesSrcDir         string
	GlobalDirectivesSrc string
	ProjectSkillsDir    string
	DataDir             string
	FromSource          bool
	SourceDir           string
	ModelProfile        string
	DryRun              bool
	NoBackup            bool
	NoMCP               bool
	NoPlugins           bool
	ProfileOnly         bool
	LinkHome            bool
	HomeDir             string
}

// ApplyResult contains summary of changes made by Apply.
type ApplyResult struct {
	Harness                 string   `json:"harness"`
	DataDir                 string   `json:"data_dir,omitempty"`
	SettingsPath            string   `json:"settings_path,omitempty"`
	AppConfigPath           string   `json:"app_config_path,omitempty"`
	BackupPath              string   `json:"backup_path,omitempty"`
	AppBackupPath           string   `json:"app_backup_path,omitempty"`
	MCPBackupPath           string   `json:"mcp_backup_path,omitempty"`
	AddedPermissions        []string `json:"added_permissions,omitempty"`
	AddedDenyPermissions    []string `json:"added_deny_permissions,omitempty"`
	AppAddedPermissions     []string `json:"app_added_permissions,omitempty"`
	AppAddedDenyPermissions []string `json:"app_added_deny_permissions,omitempty"`
	AddedMCPServers         []string `json:"added_mcp_servers,omitempty"`
	RenderedAgents          []string `json:"rendered_agents,omitempty"`
	ConfiguredProfile       string   `json:"configured_profile"`
	DryRun                  bool     `json:"dry_run"`
	Success                 bool     `json:"success"`
	Messages                []string `json:"messages"`
}

var varPattern = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(?::-([^}]*))?\}`)

func interpolateVar(val string, homeDir string) string {
	return varPattern.ReplaceAllStringFunc(val, func(m string) string {
		sub := varPattern.FindStringSubmatch(m)
		if len(sub) < 2 {
			return m
		}
		varName := sub[1]
		var defVal string
		hasDef := len(sub) > 2 && sub[2] != ""
		if hasDef {
			defVal = sub[2]
		}

		if envVal := os.Getenv(varName); envVal != "" {
			return envVal
		}
		if hasDef {
			if strings.Contains(defVal, "$HOME") {
				defVal = strings.ReplaceAll(defVal, "$HOME", homeDir)
			} else if strings.Contains(defVal, "${HOME}") {
				defVal = strings.ReplaceAll(defVal, "${HOME}", homeDir)
			} else if strings.HasPrefix(defVal, "~") {
				defVal = filepath.Join(homeDir, defVal[1:])
			}
			return defVal
		}
		if varName == "SQLITE_DEV_DB" {
			return filepath.Join(homeDir, "dev.db")
		}
		return m
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	info, err := os.Stat(src)
	if err == nil {
		_ = os.Chmod(dst, info.Mode())
	}
	return nil
}

func copyDir(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		if err := copyFile(path, target); err != nil {
			return err
		}
		if filepath.Base(filepath.Dir(path)) == "scripts" || filepath.Base(filepath.Dir(target)) == "scripts" {
			_ = os.Chmod(target, 0755)
		}
		return nil
	})
}

// Apply idempotently applies configurations to target machine.
func Apply(opts ApplyOptions) (*ApplyResult, error) {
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

	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir == "" {
		dataDir = appconfig.DefaultDataDir(homeDir)
	}
	sourceMode := opts.FromSource || strings.TrimSpace(opts.SourceDir) != ""
	sourceDir, err := appconfig.ResolveSourceDir(opts.FromSource, opts.SourceDir, homeDir)
	if err != nil {
		return nil, err
	}

	res := &ApplyResult{
		Harness:  harness,
		DryRun:   opts.DryRun,
		Messages: []string{},
	}
	if !sourceMode {
		res.DataDir = dataDir
	}
	if targetCLI {
		res.SettingsPath = settingsPath
	}
	if targetApp {
		res.AppConfigPath = appConfigPath
	}

	// 1. Load catalogs
	permCat, err := catalog.LoadEmbeddedPermissions()
	if err != nil {
		return nil, fmt.Errorf("load permissions catalog: %w", err)
	}
	standardPermissions := catalog.GetFlatStandardPermissions(permCat, homeDir)
	standardDenyPermissions := catalog.GetFlatStandardDenyPermissions(permCat, homeDir)
	standardAskPermissions := catalog.GetFlatStandardAskPermissions(permCat, homeDir)
	standardWorkspaces := appconfig.StandardWorkspaces(homeDir)

	allStandardPermissions := make([]string, 0, len(standardPermissions)+len(standardWorkspaces)*2)
	allPermSeen := make(map[string]bool)
	for _, p := range standardPermissions {
		if !allPermSeen[p] {
			allPermSeen[p] = true
			allStandardPermissions = append(allStandardPermissions, p)
		}
	}
	for _, ws := range standardWorkspaces {
		for _, op := range []string{"read_file", "write_file"} {
			perm := fmt.Sprintf("%s(%s)", op, ws)
			if !allPermSeen[perm] {
				allPermSeen[perm] = true
				allStandardPermissions = append(allStandardPermissions, perm)
			}
		}
	}

	settingsDefaults, _ := catalog.LoadEmbeddedSettingsDefaults()
	profilesCat, _ := catalog.LoadEmbeddedProfiles()

	modelProfile := opts.ModelProfile
	if modelProfile == "" {
		modelProfile = "carbon-flash"
		if profilesCat != nil && profilesCat.DefaultProfile != "" {
			modelProfile = profilesCat.DefaultProfile
		}
	}
	res.ConfiguredProfile = modelProfile

	var profInfo catalog.ProfileInfo
	if profilesCat != nil {
		if p, ok := profilesCat.Profiles[modelProfile]; ok {
			profInfo = p
		}
	}

	// 2. Antigravity CLI settings.json (when harness includes CLI)
	if targetCLI {
		existingSettings := make(map[string]interface{})
		settingsExists := false
		if data, err := os.ReadFile(settingsPath); err == nil {
			if err := json.Unmarshal(data, &existingSettings); err == nil {
				settingsExists = true
			}
		}

		if settingsDefaults != nil {
			if _, ok := existingSettings["allowNonWorkspaceAccess"]; !ok {
				existingSettings["allowNonWorkspaceAccess"] = settingsDefaults.AllowNonWorkspaceAccess
			}
			if _, ok := existingSettings["colorScheme"]; !ok {
				existingSettings["colorScheme"] = settingsDefaults.ColorScheme
			}
			if _, ok := existingSettings["model"]; !ok {
				existingSettings["model"] = settingsDefaults.Model
			}
		}

		// Permissions map
		permMap, ok := existingSettings["permissions"].(map[string]interface{})
		if !ok {
			permMap = make(map[string]interface{})
			existingSettings["permissions"] = permMap
		}

		currentAllowList, ok := permMap["allow"].([]interface{})
		if !ok {
			currentAllowList = []interface{}{}
		}

		currentAllowSet := make(map[string]bool)
		var mergedAllow []string
		for _, item := range currentAllowList {
			if s, ok := item.(string); ok {
				if !currentAllowSet[s] {
					currentAllowSet[s] = true
					mergedAllow = append(mergedAllow, s)
				}
			}
		}

		for _, p := range allStandardPermissions {
			if !currentAllowSet[p] {
				mergedAllow = append(mergedAllow, p)
				res.AddedPermissions = append(res.AddedPermissions, p)
				currentAllowSet[p] = true
			}
		}

		// Trusted workspaces
		var currentWorkspaces []string
		if wsList, ok := existingSettings["trustedWorkspaces"].([]interface{}); ok {
			for _, item := range wsList {
				if s, ok := item.(string); ok {
					currentWorkspaces = append(currentWorkspaces, s)
				}
			}
		}

		seenWS := make(map[string]bool)
		var dedupedWS []string
		for _, ws := range currentWorkspaces {
			if !seenWS[ws] {
				seenWS[ws] = true
				dedupedWS = append(dedupedWS, ws)
			}
		}
		for _, ws := range standardWorkspaces {
			if !seenWS[ws] {
				seenWS[ws] = true
				dedupedWS = append(dedupedWS, ws)
			}
		}
		existingSettings["trustedWorkspaces"] = dedupedWS
		permMap["allow"] = mergedAllow

		if len(standardDenyPermissions) > 0 {
			existingDeny := make(map[string]bool)
			var mergedDeny []string
			if curDeny, ok := permMap["deny"].([]interface{}); ok {
				for _, item := range curDeny {
					if s, ok := item.(string); ok && s != "" && !existingDeny[s] {
						existingDeny[s] = true
						mergedDeny = append(mergedDeny, s)
					}
				}
			}
			for _, p := range standardDenyPermissions {
				if !existingDeny[p] {
					mergedDeny = append(mergedDeny, p)
					res.AddedDenyPermissions = append(res.AddedDenyPermissions, p)
					existingDeny[p] = true
				}
			}
			permMap["deny"] = mergedDeny
		}

		if len(standardAskPermissions) > 0 {
			existingAsk := make(map[string]bool)
			var mergedAsk []string
			if curAsk, ok := permMap["ask"].([]interface{}); ok {
				for _, item := range curAsk {
					if s, ok := item.(string); ok && s != "" && !existingAsk[s] {
						existingAsk[s] = true
						mergedAsk = append(mergedAsk, s)
					}
				}
			}
			for _, p := range standardAskPermissions {
				if !existingAsk[p] {
					mergedAsk = append(mergedAsk, p)
					existingAsk[p] = true
				}
			}
			permMap["ask"] = mergedAsk
		}

		// Profile recording in settings
		existingSettings["orchestrationProfile"] = modelProfile
		existingSettings["orchestration"] = map[string]interface{}{
			"profile":      modelProfile,
			"description":  profInfo.Description,
			"root_model":   profInfo.RootModel,
			"worker_model": profInfo.WorkerModel,
			"root_slug":    profInfo.RootSlug,
		}

		// 3. Backup & write settings.json
		if !opts.DryRun {
			if settingsExists && !opts.NoBackup {
				ts := time.Now().Format("20060102_150405")
				backup := fmt.Sprintf("%s.bak.%s", settingsPath, ts)
				_ = copyFile(settingsPath, backup)
				res.BackupPath = backup
				res.Messages = append(res.Messages, fmt.Sprintf("Created backup: %s", backup))
			}
			if err := os.MkdirAll(filepath.Dir(settingsPath), 0755); err != nil {
				return nil, fmt.Errorf("mkdir settings dir: %w", err)
			}
			data, err := json.MarshalIndent(existingSettings, "", "  ")
			if err != nil {
				return nil, fmt.Errorf("marshal settings: %w", err)
			}
			if err := os.WriteFile(settingsPath, data, 0644); err != nil {
				return nil, fmt.Errorf("write settings file: %w", err)
			}
			res.Messages = append(res.Messages, fmt.Sprintf("Updated %s", settingsPath))
		} else {
			res.Messages = append(res.Messages, "[DRY-RUN] Skipped writing settings.json updates.")
		}
	}

	// 3b. Antigravity App config.json (when harness includes App and config exists or is explicitly targeted)
	if targetApp {
		appCfg, appExists, err := appconfig.ReadConfig(appConfigPath)
		if err != nil {
			return nil, err
		}
		if appCfg == nil {
			appCfg = make(map[string]interface{})
		}

		var enablePlugins []string
		if !opts.NoPlugins {
			enablePlugins = appconfig.StandardPlugins
		}

		beforeAppDeny := appconfig.ExtractGlobalDenySet(appCfg)
		addedAppPerms, _ := appconfig.MergeGovernance(appCfg, appconfig.MergeGovernanceOptions{
			Permissions:     allStandardPermissions,
			DenyPermissions: standardDenyPermissions,
			AskPermissions:  standardAskPermissions,
			EnablePlugins:   enablePlugins,
			ApplyDefaults:   true,
		})
		res.AppAddedPermissions = addedAppPerms
		for _, p := range standardDenyPermissions {
			if !beforeAppDeny[p] {
				res.AppAddedDenyPermissions = append(res.AppAddedDenyPermissions, p)
			}
		}

		if !opts.DryRun {
			backupPath, err := appconfig.WriteConfig(appConfigPath, appCfg, appExists, !opts.NoBackup)
			if err != nil {
				return nil, err
			}
			if backupPath != "" {
				res.AppBackupPath = backupPath
				res.Messages = append(res.Messages, fmt.Sprintf("Created App config backup: %s", backupPath))
			}
			res.Messages = append(res.Messages, fmt.Sprintf("Updated Antigravity App config: %s (%d permissions added)", appConfigPath, len(addedAppPerms)))
		} else {
			res.Messages = append(res.Messages, fmt.Sprintf("[DRY-RUN] Skipped writing Antigravity App config updates (%s, %d permissions would be added).", appConfigPath, len(addedAppPerms)))
		}
	}

	// 4. Orchestration JSON record
	orchPath := opts.OrchestrationPath
	if orchPath == "" {
		orchPath = filepath.Join(geminiDir, "config", "orchestration.json")
	}
	if !opts.DryRun {
		orchRecord := map[string]interface{}{
			"active_profile": modelProfile,
			"updated_at":     time.Now().Format(time.RFC3339),
			"profile":        profInfo,
		}
		_ = os.MkdirAll(filepath.Dir(orchPath), 0755)
		data, _ := json.MarshalIndent(orchRecord, "", "  ")
		_ = os.WriteFile(orchPath, data, 0644)
		res.Messages = append(res.Messages, fmt.Sprintf("Recorded active orchestration profile in: %s", orchPath))
	} else {
		res.Messages = append(res.Messages, fmt.Sprintf("[DRY-RUN] Skipped writing orchestration profile to %s", orchPath))
	}

	// 4b. Materialize embedded adapters and tools in default self-contained mode
	if !sourceMode && !opts.ProfileOnly {
		adaptersDst := filepath.Join(dataDir, "adapters")
		toolsDst := filepath.Join(dataDir, "tools")
		if !opts.DryRun {
			if err := materializeEmbeddedTree("harness/adapters", adaptersDst); err != nil {
				return nil, fmt.Errorf("materialize embedded adapters: %w", err)
			}
			if err := materializeEmbeddedTree("project/tools", toolsDst); err != nil {
				return nil, fmt.Errorf("materialize embedded tools: %w", err)
			}
			res.Messages = append(res.Messages, fmt.Sprintf("Materialized embedded adapters and tools into %s", dataDir))
		} else {
			res.Messages = append(res.Messages, fmt.Sprintf("[DRY-RUN] Would materialize embedded adapters -> %s and tools -> %s", adaptersDst, toolsDst))
		}
	}

	// 5. Global Directives Linking
	directivesSrc := opts.GlobalDirectivesSrc
	if directivesSrc == "" && !opts.ProfileOnly {
		if sourceMode {
			candidate := filepath.Join(sourceDir, "harness", "rules", "AGENTS.md")
			if fileExists(candidate) {
				directivesSrc = candidate
			}
		} else {
			managedDirectives := filepath.Join(dataDir, "rules", "AGENTS.md")
			if !opts.DryRun {
				if err := materializeEmbeddedFile("harness/rules/AGENTS.md", managedDirectives, 0644); err != nil {
					return nil, fmt.Errorf("materialize embedded directives: %w", err)
				}
				res.Messages = append(res.Messages, fmt.Sprintf("Materialized embedded directives -> %s", managedDirectives))
			} else {
				res.Messages = append(res.Messages, fmt.Sprintf("[DRY-RUN] Would materialize embedded directives -> %s", managedDirectives))
			}
			directivesSrc = managedDirectives
		}
	}

	if directivesSrc != "" {
		if resolved, err := filepath.EvalSymlinks(directivesSrc); err == nil {
			directivesSrc = resolved
		}
		targetAgents := filepath.Join(geminiDir, "AGENTS.md")
		targetGemini := filepath.Join(geminiDir, "GEMINI.md")
		if !opts.DryRun {
			_ = os.MkdirAll(geminiDir, 0755)
			if filepath.Clean(directivesSrc) != filepath.Clean(targetAgents) {
				_ = os.Remove(targetAgents)
				_ = os.Symlink(directivesSrc, targetAgents)
				res.Messages = append(res.Messages, fmt.Sprintf("Linked global directives: %s -> %s", targetAgents, directivesSrc))
			}
			if filepath.Clean(directivesSrc) != filepath.Clean(targetGemini) {
				_ = os.Remove(targetGemini)
				_ = os.Symlink(directivesSrc, targetGemini)
				res.Messages = append(res.Messages, fmt.Sprintf("Linked global directives: %s -> %s", targetGemini, directivesSrc))
			}

			if opts.LinkHome {
				homeAgents := filepath.Join(homeDir, "AGENTS.md")
				homeGemini := filepath.Join(homeDir, "GEMINI.md")
				if filepath.Clean(directivesSrc) != filepath.Clean(homeAgents) {
					_ = os.Remove(homeAgents)
					_ = os.Symlink(directivesSrc, homeAgents)
				}
				if filepath.Clean(directivesSrc) != filepath.Clean(homeGemini) {
					_ = os.Remove(homeGemini)
					_ = os.Symlink(directivesSrc, homeGemini)
				}
			}
		} else {
			res.Messages = append(res.Messages, fmt.Sprintf("[DRY-RUN] Skipped symlinking directives in %s -> %s", geminiDir, directivesSrc))
		}
	}

	// 6. MCP Servers
	if !opts.NoMCP {
		mcpPath := opts.MCPPath
		if mcpPath == "" {
			mcpPath = filepath.Join(geminiDir, "config", "mcp_config.json")
		}
		mcpCat, _ := catalog.LoadEmbeddedMCP()
		if mcpCat != nil {
			userMCP := make(map[string]interface{})
			mcpExists := false
			if mcpData, err := os.ReadFile(mcpPath); err == nil {
				if err := json.Unmarshal(mcpData, &userMCP); err == nil {
					mcpExists = true
				}
			}

			srvMap, ok := userMCP["mcpServers"].(map[string]interface{})
			if !ok {
				srvMap = make(map[string]interface{})
				userMCP["mcpServers"] = srvMap
			}

			for name, srvConfig := range mcpCat.MCPServers {
				if _, ok := srvMap[name]; !ok {
					// Interpolate
					interpolatedArgs := make([]string, len(srvConfig.Args))
					for i, a := range srvConfig.Args {
						interpolatedArgs[i] = interpolateVar(a, homeDir)
					}
					srvMap[name] = map[string]interface{}{
						"command": srvConfig.Command,
						"args":    interpolatedArgs,
						"env":     srvConfig.Env,
					}
					res.AddedMCPServers = append(res.AddedMCPServers, name)
				}
			}

			if !opts.DryRun {
				if mcpExists && !opts.NoBackup {
					ts := time.Now().Format("20060102_150405")
					mcpBackup := fmt.Sprintf("%s.bak.%s", mcpPath, ts)
					_ = copyFile(mcpPath, mcpBackup)
					res.MCPBackupPath = mcpBackup
					res.Messages = append(res.Messages, fmt.Sprintf("Created MCP backup: %s", mcpBackup))
				}
				_ = os.MkdirAll(filepath.Dir(mcpPath), 0755)
				data, _ := json.MarshalIndent(userMCP, "", "  ")
				_ = os.WriteFile(mcpPath, data, 0644)
				res.Messages = append(res.Messages, fmt.Sprintf("Updated %s", mcpPath))
			} else {
				res.Messages = append(res.Messages, "[DRY-RUN] Skipped writing mcp_config.json updates.")
			}
		}
	}

	// 7. Standard Plugins Deployment
	if !opts.NoPlugins && !opts.ProfileOnly {
		pluginsSrc := opts.PluginsSrcDir
		embeddedPluginsMode := false
		if pluginsSrc == "" {
			if sourceMode {
				candidate := filepath.Join(sourceDir, "harness", "plugins")
				if fileExistsDir(candidate) {
					pluginsSrc = candidate
				}
			} else {
				embeddedPluginsMode = true
				managedPlugins := filepath.Join(dataDir, "plugins")
				if !opts.DryRun {
					if err := materializeEmbeddedTree("harness/plugins", managedPlugins); err != nil {
						return nil, fmt.Errorf("materialize embedded plugins: %w", err)
					}
					res.Messages = append(res.Messages, fmt.Sprintf("Materialized embedded plugins -> %s", managedPlugins))
				} else {
					res.Messages = append(res.Messages, fmt.Sprintf("[DRY-RUN] Would materialize embedded plugins -> %s", managedPlugins))
				}
				pluginsSrc = managedPlugins
			}
		}

		pluginsDir := opts.PluginsDir
		if pluginsDir == "" {
			pluginsDir = filepath.Join(geminiDir, "config", "plugins")
		}

		if opts.DryRun && embeddedPluginsMode {
			if entries, err := fs.ReadDir(agentkit.RuntimeAssetsFS, "harness/plugins"); err == nil {
				for _, entry := range entries {
					if entry.IsDir() {
						if _, err := fs.Stat(agentkit.RuntimeAssetsFS, "harness/plugins/"+entry.Name()+"/plugin.json"); err == nil {
							targetPlugin := filepath.Join(pluginsDir, entry.Name())
							res.Messages = append(res.Messages, fmt.Sprintf("[DRY-RUN] Skipped deploying plugin %s -> %s", entry.Name(), targetPlugin))
						}
					}
				}
			}
		} else if pluginsSrc != "" && fileExistsDir(pluginsSrc) {
			entries, _ := os.ReadDir(pluginsSrc)
			for _, entry := range entries {
				if entry.IsDir() {
					manifestPath := filepath.Join(pluginsSrc, entry.Name(), "plugin.json")
					if fileExists(manifestPath) {
						targetPlugin := filepath.Join(pluginsDir, entry.Name())
						if !opts.DryRun {
							_ = copyDir(filepath.Join(pluginsSrc, entry.Name()), targetPlugin)
							res.Messages = append(res.Messages, fmt.Sprintf("Deployed standard plugin: %s -> %s", entry.Name(), targetPlugin))
						} else {
							res.Messages = append(res.Messages, fmt.Sprintf("[DRY-RUN] Skipped deploying plugin %s -> %s", entry.Name(), targetPlugin))
						}
					}
				}
			}
		}

		// 7b. Sync canonical portable roles into Antigravity plugin Custom Agents
		rolesSrc := opts.RolesSrcDir
		embeddedRolesMode := false
		if rolesSrc == "" {
			if sourceMode {
				candidate := filepath.Join(sourceDir, "harness", "roles")
				if fileExistsDir(candidate) {
					rolesSrc = candidate
				}
			} else {
				embeddedRolesMode = true
				managedRoles := filepath.Join(dataDir, "roles")
				if !opts.DryRun {
					if err := materializeEmbeddedTree("harness/roles", managedRoles); err != nil {
						return nil, fmt.Errorf("materialize embedded roles: %w", err)
					}
					res.Messages = append(res.Messages, fmt.Sprintf("Materialized embedded roles -> %s", managedRoles))
				} else {
					res.Messages = append(res.Messages, fmt.Sprintf("[DRY-RUN] Would materialize embedded roles -> %s", managedRoles))
				}
				rolesSrc = managedRoles
			}
		}

		if (rolesSrc != "" && fileExistsDir(rolesSrc)) || (embeddedRolesMode && opts.DryRun) {
			if rolesCat, err := catalog.LoadEmbeddedRoles(); err == nil && len(rolesCat.Roles) > 0 {
				var roleKeys []string
				for k := range rolesCat.Roles {
					roleKeys = append(roleKeys, k)
				}
				sort.Strings(roleKeys)

				agentsDir := filepath.Join(pluginsDir, "autonomous-orchestrator", "agents")
				for _, k := range roleKeys {
					role := rolesCat.Roles[k]
					var briefBytes []byte
					if embeddedRolesMode && opts.DryRun {
						briefBytes, err = agentkit.RuntimeAssetsFS.ReadFile("harness/roles/" + filepath.Base(role.BriefPath))
					} else {
						briefFile := filepath.Join(rolesSrc, filepath.Base(role.BriefPath))
						briefBytes, err = os.ReadFile(briefFile)
					}
					if err != nil {
						continue
					}
					rendered, err := rolesCat.RenderAntigravityAgent(role, string(briefBytes))
					if err != nil {
						continue
					}
					targetAgent := filepath.Join(agentsDir, role.Name+".md")
					res.RenderedAgents = append(res.RenderedAgents, role.Name)
					if !opts.DryRun {
						if err := os.MkdirAll(agentsDir, 0755); err == nil {
							_ = os.WriteFile(targetAgent, []byte(rendered), 0644)
							res.Messages = append(res.Messages, fmt.Sprintf("Synced Custom Agent: %s -> %s", role.Name, targetAgent))
						}
					} else {
						res.Messages = append(res.Messages, fmt.Sprintf("[DRY-RUN] Skipped syncing Custom Agent %s -> %s", role.Name, targetAgent))
					}
				}
			}
		}
	}

	// 8. Global Skills Registry
	skillsDir := opts.ProjectSkillsDir
	embeddedSkillsMode := false
	if skillsDir == "" && !opts.ProfileOnly {
		if sourceMode {
			candidate := filepath.Join(sourceDir, "project", "skills")
			if fileExistsDir(candidate) {
				skillsDir = candidate
			}
		} else {
			embeddedSkillsMode = true
			managedSkills := filepath.Join(dataDir, "skills")
			if !opts.DryRun {
				if err := materializeEmbeddedTree("project/skills", managedSkills); err != nil {
					return nil, fmt.Errorf("materialize embedded skills: %w", err)
				}
				res.Messages = append(res.Messages, fmt.Sprintf("Materialized embedded skills -> %s", managedSkills))
			} else {
				res.Messages = append(res.Messages, fmt.Sprintf("[DRY-RUN] Would materialize embedded skills -> %s", managedSkills))
			}
			skillsDir = managedSkills
		}
	}

	if (skillsDir != "" && fileExistsDir(skillsDir)) || (embeddedSkillsMode && opts.DryRun) {
		skillsDir = filepath.Clean(skillsDir)
		skillsPath := filepath.Join(geminiDir, "config", "skills.json")
		skillsData := map[string]interface{}{"entries": []interface{}{}}
		if data, err := os.ReadFile(skillsPath); err == nil {
			var parsed map[string]interface{}
			if err := json.Unmarshal(data, &parsed); err == nil && parsed != nil {
				skillsData = parsed
			}
		}

		entries, ok := skillsData["entries"].([]interface{})
		if !ok {
			entries = []interface{}{}
		}

		alreadyRegistered := false
		updatedEntries := make([]interface{}, 0, len(entries)+1)
		for _, e := range entries {
			if em, ok := e.(map[string]interface{}); ok {
				p, _ := em["path"].(string)
				if filepath.Clean(p) == skillsDir {
					if !alreadyRegistered {
						em["path"] = skillsDir
						updatedEntries = append(updatedEntries, em)
						alreadyRegistered = true
					}
					continue
				}
				if embeddedSkillsMode && isLegacyRepoSkillsPath(p, homeDir) {
					if !alreadyRegistered {
						em["path"] = skillsDir
						updatedEntries = append(updatedEntries, em)
						alreadyRegistered = true
					}
					continue
				}
				updatedEntries = append(updatedEntries, em)
			} else {
				updatedEntries = append(updatedEntries, e)
			}
		}

		if !alreadyRegistered {
			updatedEntries = append(updatedEntries, map[string]interface{}{"path": skillsDir})
		}

		// Thin designkit skill bridge: register ~/Projects/designkit/skills when present on disk.
		designkitSkillsDir := filepath.Clean(filepath.Join(homeDir, "Projects", "designkit", "skills"))
		if fileExistsDir(designkitSkillsDir) {
			designkitRegistered := false
			for _, e := range updatedEntries {
				if em, ok := e.(map[string]interface{}); ok {
					if p, _ := em["path"].(string); filepath.Clean(p) == designkitSkillsDir {
						designkitRegistered = true
						break
					}
				}
			}
			if !designkitRegistered {
				updatedEntries = append(updatedEntries, map[string]interface{}{"path": designkitSkillsDir})
			}
		}

		skillsData["entries"] = updatedEntries

		if !opts.DryRun {
			_ = os.MkdirAll(filepath.Dir(skillsPath), 0755)
			data, _ := json.MarshalIndent(skillsData, "", "  ")
			_ = os.WriteFile(skillsPath, data, 0644)
			res.Messages = append(res.Messages, fmt.Sprintf("Synchronized global skills registry (%s)", skillsPath))
		} else {
			res.Messages = append(res.Messages, fmt.Sprintf("[DRY-RUN] Would synchronize global skills registry (%s)", skillsPath))
		}
	}

	res.Success = true
	return res, nil
}

func materializeEmbeddedFile(srcPath, dstPath string, mode os.FileMode) error {
	data, err := agentkit.RuntimeAssetsFS.ReadFile(srcPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0755); err != nil {
		return err
	}
	return os.WriteFile(dstPath, data, mode)
}

func materializeEmbeddedTree(srcRoot, dstRoot string) error {
	return fs.WalkDir(agentkit.RuntimeAssetsFS, srcRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(path, srcRoot)
		rel = strings.TrimPrefix(rel, "/")
		target := dstRoot
		if rel != "" {
			target = filepath.Join(dstRoot, filepath.FromSlash(rel))
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		mode := os.FileMode(0644)
		if isExecutableEmbeddedPath(path) {
			mode = 0755
		}
		return materializeEmbeddedFile(path, target, mode)
	})
}

func isExecutableEmbeddedPath(embedPath string) bool {
	if strings.Contains(embedPath, "/scripts/") || strings.HasSuffix(embedPath, ".sh") {
		return true
	}
	if strings.HasPrefix(embedPath, "project/tools/") && strings.HasSuffix(embedPath, ".py") {
		return true
	}
	return false
}

func isLegacyRepoSkillsPath(p, homeDir string) bool {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return false
	}
	cleaned := filepath.Clean(trimmed)
	legacyHome := filepath.Clean(filepath.Join(homeDir, "Projects", "agentkit", "project", "skills"))
	tildeLegacy := filepath.Clean(filepath.Join("~", "Projects", "agentkit", "project", "skills"))
	if cleaned == legacyHome || cleaned == tildeLegacy {
		return true
	}
	return strings.HasSuffix(filepath.ToSlash(cleaned), "/Projects/agentkit/project/skills")
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func fileExistsDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
