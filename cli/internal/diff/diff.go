package diff

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Cooper-Wallace/agentkit/cli/internal/appconfig"
	"github.com/Cooper-Wallace/agentkit/cli/internal/catalog"
)

// DiffResult holds the differences between settings/app config/mcp and the repository baseline.
type DiffResult struct {
	Harness                string   `json:"harness"`
	SettingsPath           string   `json:"settings_path,omitempty"`
	AppConfigPath          string   `json:"app_config_path,omitempty"`
	MCPPath                string   `json:"mcp_path,omitempty"`
	MissingStandard        []string `json:"missing_permissions,omitempty"`
	MissingStandardDeny    []string `json:"missing_deny_permissions,omitempty"`
	CustomPermissions      []string `json:"custom_permissions,omitempty"`
	AppMissingStandard     []string `json:"app_missing_permissions,omitempty"`
	AppMissingStandardDeny []string `json:"app_missing_deny_permissions,omitempty"`
	AppCustomPermissions   []string `json:"app_custom_permissions,omitempty"`
	MissingMCPServers      []string `json:"missing_mcp_servers,omitempty"`
	CustomMCPServers       []string `json:"custom_mcp_servers,omitempty"`
	HasDiff                bool     `json:"has_diff"`
}

// DiffOptions specifies parameters for diffing.
type DiffOptions struct {
	Harness       string
	SettingsPath  string
	AppConfigPath string
	MCPPath       string
	NoMCP         bool
	HomeDir       string
}

// Diff computes the differences between target settings/app config/mcp and the baseline catalogs.
func Diff(opts DiffOptions) (*DiffResult, error) {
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

	geminiDir := filepath.Join(homeDir, ".gemini")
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

	permCat, err := catalog.LoadEmbeddedPermissions()
	if err != nil {
		return nil, fmt.Errorf("load permissions catalog: %w", err)
	}
	standardPerms := catalog.GetFlatStandardPermissions(permCat, homeDir)
	standardDenyPerms := catalog.GetFlatStandardDenyPermissions(permCat, homeDir)
	stdSet := make(map[string]bool)
	for _, p := range standardPerms {
		stdSet[p] = true
	}

	var missingStandard []string
	var missingStandardDeny []string
	var customPermissions []string
	var resolvedSettingsPath string
	if targetCLI {
		settingsData, err := os.ReadFile(settingsPath)
		if err != nil {
			return nil, fmt.Errorf("target settings file not found: %s", settingsPath)
		}

		var userSettings map[string]interface{}
		if err := json.Unmarshal(settingsData, &userSettings); err != nil {
			return nil, fmt.Errorf("parse settings file: %w", err)
		}
		resolvedSettingsPath = settingsPath

		userAllow := make(map[string]bool)
		userDeny := make(map[string]bool)
		if pMap, ok := userSettings["permissions"].(map[string]interface{}); ok {
			if allowList, ok := pMap["allow"].([]interface{}); ok {
				for _, item := range allowList {
					if s, ok := item.(string); ok {
						userAllow[s] = true
					}
				}
			}
			if denyList, ok := pMap["deny"].([]interface{}); ok {
				for _, item := range denyList {
					if s, ok := item.(string); ok {
						userDeny[s] = true
					}
				}
			}
		}

		for _, p := range standardPerms {
			if !userAllow[p] {
				missingStandard = append(missingStandard, p)
			}
		}
		sort.Strings(missingStandard)

		for _, p := range standardDenyPerms {
			if !userDeny[p] {
				missingStandardDeny = append(missingStandardDeny, p)
			}
		}
		sort.Strings(missingStandardDeny)

		for p := range userAllow {
			if !stdSet[p] {
				customPermissions = append(customPermissions, p)
			}
		}
		sort.Strings(customPermissions)
	}

	var appMissing []string
	var appMissingDeny []string
	var appCustom []string
	var resolvedAppConfigPath string
	if targetApp {
		appCfg, appExists, err := appconfig.ReadConfig(appConfigPath)
		if err != nil {
			return nil, err
		}
		if !appExists {
			return nil, fmt.Errorf("target Antigravity App config not found: %s", appConfigPath)
		}
		resolvedAppConfigPath = appConfigPath
		appAllow := appconfig.ExtractGlobalAllowSet(appCfg)
		appDeny := appconfig.ExtractGlobalDenySet(appCfg)

		for _, p := range standardPerms {
			if !appAllow[p] {
				appMissing = append(appMissing, p)
			}
		}
		sort.Strings(appMissing)

		for _, p := range standardDenyPerms {
			if !appDeny[p] {
				appMissingDeny = append(appMissingDeny, p)
			}
		}
		sort.Strings(appMissingDeny)

		for p := range appAllow {
			if !stdSet[p] {
				appCustom = append(appCustom, p)
			}
		}
		sort.Strings(appCustom)
	}

	// MCP diff
	var missingMCP []string
	var customMCP []string
	mcpPath := opts.MCPPath
	if !opts.NoMCP {
		if mcpPath == "" {
			mcpPath = filepath.Join(geminiDir, "config", "mcp_config.json")
		}
		mcpCat, err := catalog.LoadEmbeddedMCP()
		if err == nil {
			stdMCPServers := make(map[string]bool)
			for s := range mcpCat.MCPServers {
				stdMCPServers[s] = true
			}

			userMCPServers := make(map[string]bool)
			if mcpData, err := os.ReadFile(mcpPath); err == nil {
				var userMCP map[string]interface{}
				if err := json.Unmarshal(mcpData, &userMCP); err == nil {
					if srvMap, ok := userMCP["mcpServers"].(map[string]interface{}); ok {
						for s := range srvMap {
							userMCPServers[s] = true
						}
					}
				}
			}

			for s := range stdMCPServers {
				if !userMCPServers[s] {
					missingMCP = append(missingMCP, s)
				}
			}
			sort.Strings(missingMCP)

			for s := range userMCPServers {
				if !stdMCPServers[s] {
					customMCP = append(customMCP, s)
				}
			}
			sort.Strings(customMCP)
		}
	}

	hasDiff := len(missingStandard) > 0 || len(missingStandardDeny) > 0 || len(customPermissions) > 0 ||
		len(appMissing) > 0 || len(appMissingDeny) > 0 || len(appCustom) > 0 ||
		len(missingMCP) > 0 || len(customMCP) > 0

	return &DiffResult{
		Harness:                harness,
		SettingsPath:           resolvedSettingsPath,
		AppConfigPath:          resolvedAppConfigPath,
		MCPPath:                mcpPath,
		MissingStandard:        missingStandard,
		MissingStandardDeny:    missingStandardDeny,
		CustomPermissions:      customPermissions,
		AppMissingStandard:     appMissing,
		AppMissingStandardDeny: appMissingDeny,
		AppCustomPermissions:   appCustom,
		MissingMCPServers:      missingMCP,
		CustomMCPServers:       customMCP,
		HasDiff:                hasDiff,
	}, nil
}

// FormatDiff formats DiffResult for terminal output.
func FormatDiff(res *DiffResult) string {
	if !res.HasDiff {
		return "Local permissions perfectly match the repository baseline.\n"
	}

	var sb strings.Builder
	if res.SettingsPath != "" {
		sb.WriteString(fmt.Sprintf("Diffing Settings against Baseline: %s\n", res.SettingsPath))
	}
	if res.AppConfigPath != "" {
		sb.WriteString(fmt.Sprintf("Diffing Antigravity App Config against Baseline: %s\n", res.AppConfigPath))
	}

	if len(res.MissingStandard) > 0 {
		sb.WriteString(fmt.Sprintf("Missing Standard Permissions (%d permissions to be added):\n", len(res.MissingStandard)))
		for _, p := range res.MissingStandard {
			sb.WriteString(fmt.Sprintf("  - %s\n", p))
		}
	}

	if len(res.MissingStandardDeny) > 0 {
		sb.WriteString(fmt.Sprintf("Missing Standard Deny Guardrails (%d deny rules to be added):\n", len(res.MissingStandardDeny)))
		for _, p := range res.MissingStandardDeny {
			sb.WriteString(fmt.Sprintf("  - %s\n", p))
		}
	}

	if len(res.CustomPermissions) > 0 {
		sb.WriteString(fmt.Sprintf("Custom / Machine-Specific Permissions (%d permissions):\n", len(res.CustomPermissions)))
		for _, p := range res.CustomPermissions {
			sb.WriteString(fmt.Sprintf("  + %s\n", p))
		}
	}

	if len(res.AppMissingStandard) > 0 {
		sb.WriteString(fmt.Sprintf("Missing App Standard Permissions (%d permissions to be added):\n", len(res.AppMissingStandard)))
		for _, p := range res.AppMissingStandard {
			sb.WriteString(fmt.Sprintf("  - %s\n", p))
		}
	}

	if len(res.AppMissingStandardDeny) > 0 {
		sb.WriteString(fmt.Sprintf("Missing App Standard Deny Guardrails (%d deny rules to be added):\n", len(res.AppMissingStandardDeny)))
		for _, p := range res.AppMissingStandardDeny {
			sb.WriteString(fmt.Sprintf("  - %s\n", p))
		}
	}

	if len(res.AppCustomPermissions) > 0 {
		sb.WriteString(fmt.Sprintf("Custom / Machine-Specific App Permissions (%d permissions):\n", len(res.AppCustomPermissions)))
		for _, p := range res.AppCustomPermissions {
			sb.WriteString(fmt.Sprintf("  + %s\n", p))
		}
	}

	if len(res.MissingMCPServers) > 0 {
		sb.WriteString(fmt.Sprintf("Missing Standard MCP Servers (%d):\n", len(res.MissingMCPServers)))
		for _, s := range res.MissingMCPServers {
			sb.WriteString(fmt.Sprintf("  - %s\n", s))
		}
	}

	if len(res.CustomMCPServers) > 0 {
		sb.WriteString(fmt.Sprintf("Custom / Machine-Specific MCP Servers (%d):\n", len(res.CustomMCPServers)))
		for _, s := range res.CustomMCPServers {
			sb.WriteString(fmt.Sprintf("  + %s\n", s))
		}
	}

	return sb.String()
}
