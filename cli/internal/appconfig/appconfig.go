package appconfig

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// HarnessBoth targets both Antigravity CLI and Antigravity App (when App config is present).
	HarnessBoth = "antigravity"
	// HarnessCLI targets only Antigravity CLI (~/.gemini/antigravity-cli/settings.json).
	HarnessCLI = "antigravity-cli"
	// HarnessApp targets only Antigravity App (~/.gemini/config/config.json).
	HarnessApp = "antigravity-app"

	// DefaultAutoExecutionPolicy is the safe sandboxed auto-execution enum for Antigravity App v2.
	DefaultAutoExecutionPolicy = "CASCADE_COMMANDS_AUTO_EXECUTION_PROCEED_IN_SANDBOX"
	// DefaultNonWorkspaceFileAccessPolicy is the safe default file boundary enum for Antigravity App v2.
	DefaultNonWorkspaceFileAccessPolicy = "AGENT_SETTING_POLICY_ASK"
)

// StandardPlugins lists the harness plugins managed and enabled by agentkit.
var StandardPlugins = []string{
	"autonomous-orchestrator",
	"quota-guardian",
	"wake-lock",
}

// NormalizeHarness validates and canonicalizes the --harness flag value.
func NormalizeHarness(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", HarnessBoth, "all":
		return HarnessBoth, nil
	case HarnessCLI, "cli", "agy":
		return HarnessCLI, nil
	case HarnessApp, "app":
		return HarnessApp, nil
	default:
		return "", fmt.Errorf("unsupported harness %q (supported: %s, %s, %s)", raw, HarnessBoth, HarnessCLI, HarnessApp)
	}
}

// TargetsCLI reports whether the normalized harness includes Antigravity CLI.
func TargetsCLI(harness string) bool {
	return harness == HarnessBoth || harness == HarnessCLI
}

// TargetsApp reports whether the normalized harness can target Antigravity App.
func TargetsApp(harness string) bool {
	return harness == HarnessBoth || harness == HarnessApp
}

// DefaultCLISettingsPath returns the default Antigravity CLI settings.json path.
func DefaultCLISettingsPath(geminiDir string) string {
	return filepath.Join(geminiDir, "antigravity-cli", "settings.json")
}

// DefaultAppConfigPath returns the default Antigravity App config.json path.
func DefaultAppConfigPath(geminiDir string) string {
	return filepath.Join(geminiDir, "config", "config.json")
}

// DefaultDataDir returns the managed runtime data directory for agentkit assets.
// Precedence: $AGENTKIT_DATA_DIR > $XDG_DATA_HOME/agentkit > <homeDir>/.local/share/agentkit.
func DefaultDataDir(homeDir string) string {
	if val := strings.TrimSpace(os.Getenv("AGENTKIT_DATA_DIR")); val != "" {
		return filepath.Clean(val)
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		return filepath.Join(filepath.Clean(xdg), "agentkit")
	}
	if homeDir == "" {
		if h, err := os.UserHomeDir(); err == nil {
			homeDir = h
		}
	}
	return filepath.Join(homeDir, ".local", "share", "agentkit")
}

// ResolveSourceDir validates --source-dir or resolves a local agentkit source repository
// when --from-source is requested. Returns ("", nil) when neither is set.
func ResolveSourceDir(fromSource bool, sourceDir, homeDir string) (string, error) {
	trimmed := strings.TrimSpace(sourceDir)
	if trimmed != "" {
		info, err := os.Stat(trimmed)
		if err != nil || !info.IsDir() {
			return "", fmt.Errorf("source directory does not exist: %s", trimmed)
		}
		if abs, err := filepath.Abs(trimmed); err == nil {
			return abs, nil
		}
		return filepath.Clean(trimmed), nil
	}
	if !fromSource {
		return "", nil
	}

	if looksLikeAgentkitSource(".") {
		if abs, err := filepath.Abs("."); err == nil {
			return abs, nil
		}
		return ".", nil
	}
	if homeDir == "" {
		if h, err := os.UserHomeDir(); err == nil {
			homeDir = h
		}
	}
	defaultRepo := filepath.Join(homeDir, "Projects", "agentkit")
	if info, err := os.Stat(defaultRepo); err == nil && info.IsDir() {
		return filepath.Clean(defaultRepo), nil
	}
	return "", fmt.Errorf("--from-source specified but no local agentkit source repository found in current directory or %s", defaultRepo)
}

func looksLikeAgentkitSource(dir string) bool {
	markers := []string{
		filepath.Join(dir, "harness", "rules", "AGENTS.md"),
		filepath.Join(dir, "harness", "plugins"),
		filepath.Join(dir, "project", "skills"),
	}
	for _, m := range markers {
		if _, err := os.Stat(m); err == nil {
			return true
		}
	}
	return false
}

// ShouldTargetApp determines whether App config operations should run for the given
// normalized harness, resolved App config path, and whether the path was explicitly set.
// Under HarnessApp or an explicit path, App is always targeted; under HarnessBoth, App
// is targeted automatically whenever config.json exists (including when unreadable due to
// OS permissions so callers can report a guarded failure instead of silently skipping).
func ShouldTargetApp(harness, appConfigPath string, explicitPath bool) bool {
	if !TargetsApp(harness) {
		return false
	}
	if harness == HarnessApp || explicitPath {
		return true
	}
	info, err := os.Stat(appConfigPath)
	if err == nil {
		return !info.IsDir()
	}
	return errors.Is(err, os.ErrPermission)
}

// StandardWorkspaces returns the canonical workspace paths whitelisted across harnesses.
func StandardWorkspaces(homeDir string) []string {
	workspaces := []string{
		filepath.Join(homeDir, "Documents", "AgentVault"),
		filepath.Join(homeDir, "AgentVault"),
		filepath.Join(homeDir, "Projects", "agentkit"),
		filepath.Join(homeDir, "Projects", "repokit"),
		filepath.Join(homeDir, "Projects", "designkit"),
	}
	for _, envVar := range []string{"AGENTKIT_VAULT_PATH", "AGENTKIT_AGENTVAULT_PATH"} {
		if val := os.Getenv(envVar); val != "" {
			workspaces = append(workspaces, val)
		}
	}
	return dedupeStrings(workspaces)
}

// ReadConfig loads and parses an Antigravity App config.json file.
// Returns (nil, false, nil) if the file does not exist.
// Returns a non-nil error if the file exists but cannot be read (e.g., permission denied)
// or contains malformed JSON.
func ReadConfig(path string) (map[string]interface{}, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		if errors.Is(err, os.ErrPermission) {
			return nil, true, fmt.Errorf("cannot read Antigravity App config %s (permission denied; run agentkit from your user shell): %w", path, err)
		}
		return nil, false, fmt.Errorf("read Antigravity App config %s: %w", path, err)
	}

	var cfg map[string]interface{}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, true, fmt.Errorf("parse Antigravity App config %s (refusing to overwrite malformed JSON): %w", path, err)
	}
	if cfg == nil {
		return nil, true, fmt.Errorf("parse Antigravity App config %s: expected JSON object", path)
	}
	return cfg, true, nil
}

// ExtractGlobalGrantSet returns a set of permission strings from
// userSettings.globalPermissionGrants.<listKey> (e.g. "allow", "deny", "ask").
func ExtractGlobalGrantSet(cfg map[string]interface{}, listKey string) map[string]bool {
	grantSet := make(map[string]bool)
	if cfg == nil {
		return grantSet
	}
	us, ok := cfg["userSettings"].(map[string]interface{})
	if !ok {
		return grantSet
	}
	grants, ok := us["globalPermissionGrants"].(map[string]interface{})
	if !ok {
		return grantSet
	}
	for _, s := range extractStringSlice(grants[listKey]) {
		if s != "" {
			grantSet[s] = true
		}
	}
	return grantSet
}

// ExtractGlobalAllowSet returns a set of permission strings from
// userSettings.globalPermissionGrants.allow.
func ExtractGlobalAllowSet(cfg map[string]interface{}) map[string]bool {
	return ExtractGlobalGrantSet(cfg, "allow")
}

// ExtractGlobalDenySet returns a set of permission strings from
// userSettings.globalPermissionGrants.deny.
func ExtractGlobalDenySet(cfg map[string]interface{}) map[string]bool {
	return ExtractGlobalGrantSet(cfg, "deny")
}

// ExtractGlobalAskSet returns a set of permission strings from
// userSettings.globalPermissionGrants.ask.
func ExtractGlobalAskSet(cfg map[string]interface{}) map[string]bool {
	return ExtractGlobalGrantSet(cfg, "ask")
}

func extractStringSlice(raw interface{}) []string {
	switch list := raw.(type) {
	case []string:
		return list
	case []interface{}:
		out := make([]string, 0, len(list))
		for _, item := range list {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

// HasFileGrant checks whether allowSet authorizes op (e.g. "read_file" or "write_file")
// for absPath, matching either the canonical absolute path or its ~/ shorthand.
func HasFileGrant(allowSet map[string]bool, op, absPath, homeDir string) bool {
	if allowSet[fmt.Sprintf("%s(%s)", op, absPath)] {
		return true
	}
	if homeDir != "" {
		prefix := filepath.Clean(homeDir) + string(filepath.Separator)
		cleaned := filepath.Clean(absPath)
		if strings.HasPrefix(cleaned, prefix) {
			tildePath := "~" + string(filepath.Separator) + strings.TrimPrefix(cleaned, prefix)
			if allowSet[fmt.Sprintf("%s(%s)", op, tildePath)] {
				return true
			}
		}
	}
	return false
}

// IsPluginEnabled reports whether pluginName is explicitly enabled in config.json.
// Returns (enabled, configured) where configured is true if a plugins.<name> entry exists.
func IsPluginEnabled(cfg map[string]interface{}, pluginName string) (bool, bool) {
	if cfg == nil {
		return false, false
	}
	pluginsMap, ok := cfg["plugins"].(map[string]interface{})
	if !ok {
		return false, false
	}
	entry, ok := pluginsMap[pluginName].(map[string]interface{})
	if !ok {
		return false, false
	}
	enabledVal, hasEnabled := entry["enabled"]
	if !hasEnabled {
		return true, true
	}
	if b, ok := enabledVal.(bool); ok {
		return b, true
	}
	return false, true
}

// TerminalSandboxEnabled reports whether userSettings.enableTerminalSandbox is enabled.
// When unset in Antigravity App v2, terminal sandboxing defaults to enabled.
func TerminalSandboxEnabled(cfg map[string]interface{}) (bool, bool) {
	if cfg == nil {
		return true, false
	}
	us, ok := cfg["userSettings"].(map[string]interface{})
	if !ok {
		return true, false
	}
	val, exists := us["enableTerminalSandbox"]
	if !exists {
		return true, false
	}
	if b, ok := val.(bool); ok {
		return b, true
	}
	return true, false
}

// MergeGovernanceOptions controls non-destructive merging into Antigravity App config.json.
type MergeGovernanceOptions struct {
	Permissions     []string
	DenyPermissions []string
	AskPermissions  []string
	EnablePlugins   []string
	ApplyDefaults   bool
}

func mergeGrantList(grants map[string]interface{}, key string, toAdd []string) ([]string, bool) {
	if len(toAdd) == 0 {
		return nil, false
	}
	currentSet := make(map[string]bool)
	var merged []string
	for _, s := range extractStringSlice(grants[key]) {
		if !currentSet[s] {
			currentSet[s] = true
			merged = append(merged, s)
		}
	}
	var added []string
	changed := false
	for _, perm := range toAdd {
		if perm == "" {
			continue
		}
		if !currentSet[perm] {
			currentSet[perm] = true
			merged = append(merged, perm)
			added = append(added, perm)
			changed = true
		}
	}
	grants[key] = merged
	return added, changed
}

// MergeGovernance idempotently merges permissions, safe default settings, and plugin
// enablement into an Antigravity App config map without disturbing existing keys
// (such as sidecars, remoteControl settings, marketplace plugins, or deny/ask grants).
// Returns the newly added permissions and whether any field in cfg was changed.
func MergeGovernance(cfg map[string]interface{}, opts MergeGovernanceOptions) ([]string, bool) {
	if cfg == nil {
		return nil, false
	}
	modified := false

	us, ok := cfg["userSettings"].(map[string]interface{})
	if !ok {
		us = make(map[string]interface{})
		cfg["userSettings"] = us
		modified = true
	}

	if opts.ApplyDefaults {
		if _, exists := us["permissionGrantsV2Migrated"]; !exists {
			us["permissionGrantsV2Migrated"] = true
			modified = true
		}
		if _, exists := us["enableTerminalSandbox"]; !exists {
			us["enableTerminalSandbox"] = true
			modified = true
		}
		if _, exists := us["autoExecutionPolicy"]; !exists {
			us["autoExecutionPolicy"] = DefaultAutoExecutionPolicy
			modified = true
		}
		if _, exists := us["nonWorkspaceFileAccessPolicy"]; !exists {
			us["nonWorkspaceFileAccessPolicy"] = DefaultNonWorkspaceFileAccessPolicy
			modified = true
		}
	}

	var addedPerms []string
	if len(opts.Permissions) > 0 || len(opts.DenyPermissions) > 0 || len(opts.AskPermissions) > 0 {
		grants, ok := us["globalPermissionGrants"].(map[string]interface{})
		if !ok {
			grants = make(map[string]interface{})
			us["globalPermissionGrants"] = grants
			modified = true
		}

		if added, ch := mergeGrantList(grants, "allow", opts.Permissions); ch {
			addedPerms = added
			modified = true
		}
		if _, ch := mergeGrantList(grants, "deny", opts.DenyPermissions); ch {
			modified = true
		}
		if _, ch := mergeGrantList(grants, "ask", opts.AskPermissions); ch {
			modified = true
		}
	}

	if len(opts.EnablePlugins) > 0 {
		pluginsMap, ok := cfg["plugins"].(map[string]interface{})
		if !ok {
			pluginsMap = make(map[string]interface{})
			cfg["plugins"] = pluginsMap
			modified = true
		}
		for _, pName := range opts.EnablePlugins {
			entry, ok := pluginsMap[pName].(map[string]interface{})
			if !ok {
				entry = make(map[string]interface{})
				pluginsMap[pName] = entry
				modified = true
			}
			if cur, ok := entry["enabled"].(bool); !ok || !cur {
				entry["enabled"] = true
				modified = true
			}
		}
	}

	return addedPerms, modified
}

// WriteConfig writes config.json with an optional timestamped backup, preserving
// existing file permissions (or defaulting to 0600 for newly created files).
func WriteConfig(path string, cfg map[string]interface{}, existed, createBackup bool) (string, error) {
	var backupPath string
	mode := os.FileMode(0600)

	if existed {
		if info, err := os.Stat(path); err == nil {
			mode = info.Mode()
		}
		if createBackup {
			ts := time.Now().Format("20060102_150405")
			backupPath = fmt.Sprintf("%s.bak.%s", path, ts)
			if err := copyFileWithMode(path, backupPath, mode); err != nil {
				return "", fmt.Errorf("backup Antigravity App config %s: %w", path, err)
			}
		}
	}

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return backupPath, fmt.Errorf("mkdir App config dir: %w", err)
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return backupPath, fmt.Errorf("marshal Antigravity App config: %w", err)
	}
	data = append(data, '\n')

	if err := os.WriteFile(path, data, mode); err != nil {
		return backupPath, fmt.Errorf("write Antigravity App config %s: %w", path, err)
	}
	return backupPath, nil
}

func copyFileWithMode(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, in)
	return err
}

func dedupeStrings(items []string) []string {
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, s := range items {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
