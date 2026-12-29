package catalog

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/Cooper-Wallace/agentkit"
)

// PermissionsCatalog represents the permissions.json specification.
type PermissionsCatalog struct {
	Schema      string                        `json:"$schema,omitempty"`
	Version     string                        `json:"version,omitempty"`
	Description string                        `json:"description,omitempty"`
	Categories  map[string]PermissionCategory `json:"categories"`
	MCPTools    map[string]PermissionGroup    `json:"mcp_tools,omitempty"`
	Tools       map[string]PermissionGroup    `json:"tools,omitempty"`
	FileAccess  map[string]PermissionGroup    `json:"file_access,omitempty"`
	Deny        []string                      `json:"deny,omitempty"`
	Ask         []string                      `json:"ask,omitempty"`
}

// PermissionCategory groups command definitions.
type PermissionCategory struct {
	Description string   `json:"description,omitempty"`
	Commands    []string `json:"commands"`
}

// PermissionGroup contains a list of permission strings and description.
type PermissionGroup struct {
	Description string   `json:"description,omitempty"`
	Permissions []string `json:"permissions"`
}

// UnmarshalJSON handles both array of strings and object with "permissions" field.
func (p *PermissionGroup) UnmarshalJSON(data []byte) error {
	var stringList []string
	if err := json.Unmarshal(data, &stringList); err == nil {
		p.Permissions = stringList
		return nil
	}
	type Alias PermissionGroup
	var alias Alias
	if err := json.Unmarshal(data, &alias); err != nil {
		return err
	}
	*p = PermissionGroup(alias)
	return nil
}

// MCPCatalog represents standard mcp.json configuration.
type MCPCatalog struct {
	Schema       string                     `json:"$schema,omitempty"`
	Version      string                     `json:"version,omitempty"`
	Description  string                     `json:"description,omitempty"`
	MCPServers   map[string]MCPServerConfig `json:"mcpServers"`
	Requirements map[string]MCPRequirement  `json:"_requirements,omitempty"`
}

// MCPServerConfig defines an MCP server invocation.
type MCPServerConfig struct {
	Command string            `json:"command"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// MCPRequirement specifies environment/binary prerequisites.
type MCPRequirement struct {
	Description  string   `json:"description,omitempty"`
	RequiredBins []string `json:"required_bins,omitempty"`
	RequiredEnv  []string `json:"required_env,omitempty"`
	SetupHint    string   `json:"setup_hint,omitempty"`
}

// ProfilesCatalog defines model orchestration profiles.
type ProfilesCatalog struct {
	DefaultProfile    string                 `json:"default_profile"`
	DeprecatedAliases map[string]string      `json:"deprecated_aliases,omitempty"`
	Profiles          map[string]ProfileInfo `json:"profiles"`
}

// ProfileInfo holds profile tier details.
type ProfileInfo struct {
	Description     string                    `json:"description"`
	RootModel       string                    `json:"root_model"`
	WorkerModel     string                    `json:"worker_model"`
	RootSlug        string                    `json:"root_slug"`
	QuotaFallback   []string                  `json:"quota_fallback,omitempty"`
	RootReasoning   string                    `json:"root_reasoning,omitempty"`
	ComplexityTiers map[string]ComplexityTier `json:"complexity_tiers,omitempty"`
}

// ComplexityTier maps complexity levels to models.
type ComplexityTier struct {
	Model      string `json:"model,omitempty"`
	EscalateTo string `json:"escalate_to,omitempty"`
	Use        string `json:"use,omitempty"`
}

// QuotaCatalog represents quota thresholds and routing rules.
type QuotaCatalog struct {
	Thresholds        QuotaThresholds              `json:"thresholds"`
	Groups            map[string]interface{}       `json:"groups,omitempty"`
	ComplexityToModel map[string]ComplexityMapping `json:"complexity_to_model"`
	Fallbacks         map[string][]string          `json:"fallbacks"`
}

// QuotaThresholds defines quota capacity percentages.
type QuotaThresholds struct {
	SwitchThreshold float64 `json:"switch_threshold"`
	WrapupThreshold float64 `json:"wrapup_threshold"`
	CacheTTLSeconds int     `json:"cache_ttl_seconds"`
}

// ComplexityMapping defines routing target per complexity.
type ComplexityMapping struct {
	Model         string `json:"model"`
	EscalateTo    string `json:"escalate_to,omitempty"`
	Group         string `json:"group"`
	EscalateGroup string `json:"escalate_group,omitempty"`
	Use           string `json:"use,omitempty"`
}

// SettingsCatalog represents settings.default.json defaults.
type SettingsCatalog struct {
	AllowNonWorkspaceAccess bool     `json:"allowNonWorkspaceAccess"`
	ColorScheme             string   `json:"colorScheme"`
	Model                   string   `json:"model"`
	TrustedWorkspaces       []string `json:"trustedWorkspaces"`
}

// RolesCatalog represents config/roles.json — the model- and harness-agnostic
// specialist role registry shared across subagents, swarms, and design panels.
type RolesCatalog struct {
	Schema              string                       `json:"$schema,omitempty"`
	Version             string                       `json:"version,omitempty"`
	Description         string                       `json:"description,omitempty"`
	HarnessTierBindings map[string]map[string]string `json:"harness_tier_bindings"`
	Roles               map[string]RoleSpec          `json:"roles"`
}

// RoleSpec defines a canonical specialist role independent of any single model or harness.
type RoleSpec struct {
	Name                   string `json:"name"`
	Description            string `json:"description"`
	Category               string `json:"category"` // "delivery" | "design-panel"
	Tier                   string `json:"tier"`     // "fast" | "balanced" | "frontier" | "adversarial"
	PanelSeat              string `json:"panel_seat,omitempty"`
	Diversity              string `json:"diversity,omitempty"`
	PermissionsProfile     string `json:"permissions_profile"` // "read_only" | "workspace_edit" | "full_test"
	CommandExecutionPolicy string `json:"command_execution_policy,omitempty"`
	BriefPath              string `json:"brief_path"`
	Subagent               bool   `json:"subagent"`
	MainAgent              bool   `json:"main_agent"`
}

// LoadEmbeddedPermissions loads permissions from embedded config.
func LoadEmbeddedPermissions() (*PermissionsCatalog, error) {
	data, err := agentkit.ConfigFS.ReadFile("config/permissions.json")
	if err != nil {
		return nil, fmt.Errorf("read embedded permissions.json: %w", err)
	}
	return parsePermissions(data)
}

// LoadPermissionsFile loads permissions catalog from a file.
func LoadPermissionsFile(path string) (*PermissionsCatalog, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read permissions file %s: %w", path, err)
	}
	return parsePermissions(data)
}

func parsePermissions(data []byte) (*PermissionsCatalog, error) {
	var cat PermissionsCatalog
	if err := json.Unmarshal(data, &cat); err != nil {
		return nil, fmt.Errorf("unmarshal permissions catalog: %w", err)
	}
	if err := validatePermissionsCatalog(&cat); err != nil {
		return nil, err
	}
	return &cat, nil
}

func validatePermissionsCatalog(cat *PermissionsCatalog) error {
	if cat == nil {
		return nil
	}
	for catName, c := range cat.Categories {
		for _, cmd := range c.Commands {
			if err := validateCommandRegexRule(fmt.Sprintf("command(%s)", cmd)); err != nil {
				return fmt.Errorf("invalid regex in category %q command %q: %w", catName, cmd, err)
			}
		}
	}
	for _, rule := range cat.Deny {
		if err := validateCommandRegexRule(rule); err != nil {
			return fmt.Errorf("invalid regex in deny rule %q: %w", rule, err)
		}
	}
	for _, rule := range cat.Ask {
		if err := validateCommandRegexRule(rule); err != nil {
			return fmt.Errorf("invalid regex in ask rule %q: %w", rule, err)
		}
	}
	return nil
}

// validateCommandRegexRule validates command(regex:<pattern>) rules for both full-line
// and per-whitespace-token regex compilation (matching Antigravity's evaluation modes).
func validateCommandRegexRule(rule string) error {
	const prefix = "command(regex:"
	if !strings.HasPrefix(rule, prefix) || !strings.HasSuffix(rule, ")") {
		return nil
	}
	pattern := strings.TrimSuffix(strings.TrimPrefix(rule, prefix), ")")
	if strings.TrimSpace(pattern) == "" {
		return fmt.Errorf("empty regex pattern")
	}
	if _, err := regexp.Compile(pattern); err != nil {
		return fmt.Errorf("compile full pattern %q: %w", pattern, err)
	}
	for _, tok := range strings.Fields(pattern) {
		if _, err := regexp.Compile("^(?:" + tok + ")$"); err != nil {
			return fmt.Errorf("compile token %q (avoid spaces inside regex groups): %w", tok, err)
		}
	}
	return nil
}

// LoadEmbeddedMCP loads MCP config from embedded config.
func LoadEmbeddedMCP() (*MCPCatalog, error) {
	data, err := agentkit.ConfigFS.ReadFile("config/mcp.json")
	if err != nil {
		return nil, fmt.Errorf("read embedded mcp.json: %w", err)
	}
	return parseMCP(data)
}

// LoadMCPFile loads MCP config from a file.
func LoadMCPFile(path string) (*MCPCatalog, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read mcp file %s: %w", path, err)
	}
	return parseMCP(data)
}

func parseMCP(data []byte) (*MCPCatalog, error) {
	var cat MCPCatalog
	if err := json.Unmarshal(data, &cat); err != nil {
		return nil, fmt.Errorf("unmarshal mcp catalog: %w", err)
	}
	return &cat, nil
}

// LoadEmbeddedProfiles loads profiles from embedded config.
func LoadEmbeddedProfiles() (*ProfilesCatalog, error) {
	data, err := agentkit.ConfigFS.ReadFile("config/profiles.json")
	if err != nil {
		// profiles.json is a symlink in config/, so fallback to orchestration.json
		data, err = agentkit.ConfigFS.ReadFile("config/orchestration.json")
	}
	if err != nil {
		return nil, fmt.Errorf("read embedded profiles: %w", err)
	}
	return parseProfiles(data)
}

// LoadProfilesFile loads profiles from a file.
func LoadProfilesFile(path string) (*ProfilesCatalog, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read profiles file %s: %w", path, err)
	}
	return parseProfiles(data)
}

func parseProfiles(data []byte) (*ProfilesCatalog, error) {
	var cat ProfilesCatalog
	if err := json.Unmarshal(data, &cat); err != nil {
		return nil, fmt.Errorf("unmarshal profiles catalog: %w", err)
	}
	return &cat, nil
}

// LoadEmbeddedQuota loads quota catalog from embedded config.
func LoadEmbeddedQuota() (*QuotaCatalog, error) {
	data, err := agentkit.ConfigFS.ReadFile("config/quota.json")
	if err != nil {
		return nil, fmt.Errorf("read embedded quota.json: %w", err)
	}
	return parseQuota(data)
}

// LoadQuotaFile loads quota catalog from a file.
func LoadQuotaFile(path string) (*QuotaCatalog, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read quota file %s: %w", path, err)
	}
	return parseQuota(data)
}

func parseQuota(data []byte) (*QuotaCatalog, error) {
	var cat QuotaCatalog
	if err := json.Unmarshal(data, &cat); err != nil {
		return nil, fmt.Errorf("unmarshal quota catalog: %w", err)
	}
	return &cat, nil
}

// LoadEmbeddedSettingsDefaults loads default settings from embedded config.
func LoadEmbeddedSettingsDefaults() (*SettingsCatalog, error) {
	data, err := agentkit.ConfigFS.ReadFile("config/settings.default.json")
	if err != nil {
		return nil, fmt.Errorf("read embedded settings.default.json: %w", err)
	}
	return parseSettingsDefaults(data)
}

// LoadSettingsDefaultsFile loads default settings from a file.
func LoadSettingsDefaultsFile(path string) (*SettingsCatalog, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read settings defaults file %s: %w", path, err)
	}
	return parseSettingsDefaults(data)
}

func parseSettingsDefaults(data []byte) (*SettingsCatalog, error) {
	var cat SettingsCatalog
	if err := json.Unmarshal(data, &cat); err != nil {
		return nil, fmt.Errorf("unmarshal settings defaults: %w", err)
	}
	return &cat, nil
}

// LoadEmbeddedRoles loads the canonical role registry from embedded config/roles.json.
func LoadEmbeddedRoles() (*RolesCatalog, error) {
	data, err := agentkit.ConfigFS.ReadFile("config/roles.json")
	if err != nil {
		return nil, fmt.Errorf("read embedded roles.json: %w", err)
	}
	return parseRoles(data)
}

// LoadRolesFile loads a roles catalog from an explicit JSON file path.
func LoadRolesFile(path string) (*RolesCatalog, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read roles file %s: %w", path, err)
	}
	return parseRoles(data)
}

var validRoleTiers = map[string]bool{
	"fast":        true,
	"balanced":    true,
	"frontier":    true,
	"adversarial": true,
}

func parseRoles(data []byte) (*RolesCatalog, error) {
	var cat RolesCatalog
	if err := json.Unmarshal(data, &cat); err != nil {
		return nil, fmt.Errorf("unmarshal roles catalog: %w", err)
	}
	for key, role := range cat.Roles {
		if strings.TrimSpace(role.Name) == "" {
			return nil, fmt.Errorf("role %q missing required name", key)
		}
		if strings.TrimSpace(role.Description) == "" {
			return nil, fmt.Errorf("role %q missing required description", key)
		}
		if !validRoleTiers[role.Tier] {
			return nil, fmt.Errorf("role %q has invalid tier %q (supported: fast, balanced, frontier, adversarial)", key, role.Tier)
		}
		if strings.TrimSpace(role.BriefPath) == "" {
			return nil, fmt.Errorf("role %q missing required brief_path", key)
		}
	}
	return &cat, nil
}

// ResolveRoleModel resolves a RoleSpec's abstract tier to a concrete model string for the given harness.
func (c *RolesCatalog) ResolveRoleModel(harness, tier string) (string, error) {
	if c == nil {
		return "", fmt.Errorf("roles catalog is nil")
	}
	hKey := strings.ToLower(strings.TrimSpace(harness))
	switch hKey {
	case "", "antigravity", "antigravity-app", "antigravity-cli", "all":
		hKey = "antigravity"
	case "claude", "claude-code":
		hKey = "claude-code"
	}
	tierMap, ok := c.HarnessTierBindings[hKey]
	if !ok {
		return "", fmt.Errorf("unsupported harness %q in roles catalog", harness)
	}
	model, ok := tierMap[tier]
	if !ok || strings.TrimSpace(model) == "" {
		return "", fmt.Errorf("no model binding for harness %q tier %q", hKey, tier)
	}
	return model, nil
}

// RenderAntigravityAgent renders a canonical RoleSpec and its portable Markdown brief
// into an Antigravity plugin Custom Agent Markdown file with YAML frontmatter.
func (c *RolesCatalog) RenderAntigravityAgent(role RoleSpec, briefBody string) (string, error) {
	model, err := c.ResolveRoleModel("antigravity", role.Tier)
	if err != nil {
		return "", err
	}
	execPolicy := role.CommandExecutionPolicy
	if execPolicy == "" {
		execPolicy = "sandbox"
	}

	var sb strings.Builder
	sb.WriteString("---\n")
	sb.WriteString(fmt.Sprintf("name: %s\n", role.Name))
	sb.WriteString(fmt.Sprintf("description: %q\n", role.Description))
	sb.WriteString(fmt.Sprintf("model: %s\n", model))
	sb.WriteString(fmt.Sprintf("mainAgent: %t\n", role.MainAgent))
	sb.WriteString(fmt.Sprintf("subagent: %t\n", role.Subagent))
	sb.WriteString(fmt.Sprintf("commandExecutionPolicy: %s\n", execPolicy))
	sb.WriteString("---\n\n")
	sb.WriteString(strings.TrimSpace(briefBody))
	sb.WriteString("\n")
	return sb.String(), nil
}

// GetFlatStandardPermissions flattens permissions catalog into a string list.
func GetFlatStandardPermissions(catalog *PermissionsCatalog, homeDir string) []string {
	if catalog == nil {
		return nil
	}
	if homeDir == "" {
		h, err := os.UserHomeDir()
		if err == nil {
			homeDir = h
		}
	}

	var permissions []string
	seen := make(map[string]bool)

	addPerm := func(p string) {
		if !seen[p] {
			seen[p] = true
			permissions = append(permissions, p)
		}
	}

	// 1. Categories in deterministic key order
	var catKeys []string
	for k := range catalog.Categories {
		catKeys = append(catKeys, k)
	}
	sort.Strings(catKeys)
	for _, k := range catKeys {
		cat := catalog.Categories[k]
		for _, cmd := range cat.Commands {
			addPerm(fmt.Sprintf("command(%s)", cmd))
		}
	}

	// 2. MCP Tools
	var mcpKeys []string
	for k := range catalog.MCPTools {
		mcpKeys = append(mcpKeys, k)
	}
	sort.Strings(mcpKeys)
	for _, k := range mcpKeys {
		for _, p := range catalog.MCPTools[k].Permissions {
			addPerm(p)
		}
	}

	// 3. Tools
	var toolKeys []string
	for k := range catalog.Tools {
		toolKeys = append(toolKeys, k)
	}
	sort.Strings(toolKeys)
	for _, k := range toolKeys {
		for _, p := range catalog.Tools[k].Permissions {
			addPerm(p)
		}
	}

	// 4. File access (${HOME} and $HOME replaced)
	var faKeys []string
	for k := range catalog.FileAccess {
		faKeys = append(faKeys, k)
	}
	sort.Strings(faKeys)
	for _, k := range faKeys {
		for _, p := range catalog.FileAccess[k].Permissions {
			resolved := strings.ReplaceAll(p, "${HOME}", homeDir)
			resolved = strings.ReplaceAll(resolved, "$HOME", homeDir)
			addPerm(resolved)
		}
	}

	return permissions
}

func resolveAndDedupeRules(rules []string, homeDir string) []string {
	if len(rules) == 0 {
		return nil
	}
	if homeDir == "" {
		h, err := os.UserHomeDir()
		if err == nil {
			homeDir = h
		}
	}
	var out []string
	seen := make(map[string]bool, len(rules))
	for _, rule := range rules {
		resolved := strings.ReplaceAll(rule, "${HOME}", homeDir)
		resolved = strings.ReplaceAll(resolved, "$HOME", homeDir)
		if resolved == "" || seen[resolved] {
			continue
		}
		seen[resolved] = true
		out = append(out, resolved)
	}
	return out
}

// GetFlatStandardDenyPermissions returns the resolved, deduplicated deny rules from the catalog.
func GetFlatStandardDenyPermissions(catalog *PermissionsCatalog, homeDir string) []string {
	if catalog == nil {
		return nil
	}
	return resolveAndDedupeRules(catalog.Deny, homeDir)
}

// GetFlatStandardAskPermissions returns the resolved, deduplicated ask rules from the catalog.
func GetFlatStandardAskPermissions(catalog *PermissionsCatalog, homeDir string) []string {
	if catalog == nil {
		return nil
	}
	return resolveAndDedupeRules(catalog.Ask, homeDir)
}

// Ensure fs.ErrNotExist is referenced if needed
var _ = fs.ErrNotExist
