package harness

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Cooper-Wallace/agentkit/cli/internal/appconfig"
)

// MergeOutcome reports the result of merging standard governance permissions into a harness config.
type MergeOutcome struct {
	ConfigPath       string
	BackupPath       string
	AddedPermissions []string
	Existed          bool
	Modified         bool
}

// Adapter abstracts harness-specific configuration paths, permission reading, and
// non-destructive permission merging so agentkit stays harness-agnostic across
// Antigravity CLI, Antigravity App, and future AI coding harnesses (e.g. Claude Code, Codex).
type Adapter interface {
	// Name returns the canonical adapter identifier (e.g. "antigravity-cli", "antigravity-app").
	Name() string
	// Surface returns the execution surface kind ("cli", "app", "ide").
	Surface() string
	// DefaultConfigPath resolves the adapter's default configuration file path.
	DefaultConfigPath(geminiDir, homeDir string) string
	// ShouldTarget reports whether this adapter should run for the requested harness and path state.
	ShouldTarget(requestedHarness, configPath string, explicitPath bool) bool
	// ExtractAllowSet reads the adapter's current allowed permission set.
	// Returns (allowSet, existed, err).
	ExtractAllowSet(configPath string) (map[string]bool, bool, error)
	// MergePermissions idempotently merges permissions (and optional plugin enablement) into configPath.
	MergePermissions(configPath string, perms []string, enablePlugins []string, dryRun, noBackup bool) (MergeOutcome, error)
}

// Registry manages registered harness adapters and resolves composite harness names.
type Registry struct {
	mu         sync.RWMutex
	adapters   map[string]Adapter
	composites map[string][]string
	aliases    map[string]string
}

// NewRegistry creates an empty harness adapter registry.
func NewRegistry() *Registry {
	return &Registry{
		adapters:   make(map[string]Adapter),
		composites: make(map[string][]string),
		aliases:    make(map[string]string),
	}
}

// DefaultRegistry returns a Registry pre-populated with the built-in Antigravity CLI
// and Antigravity App adapters plus the composite "antigravity" meta-harness.
func DefaultRegistry() *Registry {
	reg := NewRegistry()
	_ = reg.Register(&AntigravityCLIAdapter{})
	_ = reg.Register(&AntigravityAppAdapter{})
	reg.RegisterComposite(appconfig.HarnessBoth, []string{appconfig.HarnessCLI, appconfig.HarnessApp})
	reg.RegisterAlias("", appconfig.HarnessBoth)
	reg.RegisterAlias("all", appconfig.HarnessBoth)
	reg.RegisterAlias("cli", appconfig.HarnessCLI)
	reg.RegisterAlias("agy", appconfig.HarnessCLI)
	reg.RegisterAlias("app", appconfig.HarnessApp)
	return reg
}

// Register adds a concrete harness Adapter to the registry.
func (r *Registry) Register(a Adapter) error {
	if a == nil {
		return fmt.Errorf("cannot register nil harness adapter")
	}
	name := strings.ToLower(strings.TrimSpace(a.Name()))
	if name == "" {
		return fmt.Errorf("harness adapter name must not be empty")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.adapters[name] = a
	return nil
}

// RegisterComposite maps a meta-harness name (e.g. "antigravity") to an ordered list of adapter names.
func (r *Registry) RegisterComposite(name string, targets []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.composites[strings.ToLower(strings.TrimSpace(name))] = append([]string(nil), targets...)
}

// RegisterAlias maps a shorthand alias to a canonical adapter or composite name.
func (r *Registry) RegisterAlias(alias, canonical string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.aliases[strings.ToLower(strings.TrimSpace(alias))] = strings.ToLower(strings.TrimSpace(canonical))
}

// SupportedNames returns a deterministic sorted list of canonical harness names in the registry.
func (r *Registry) SupportedNames() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	seen := make(map[string]bool)
	var out []string
	for k := range r.composites {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	for k := range r.adapters {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// ResolveTargets resolves a raw --harness value into its canonical name and ordered Adapter slice.
func (r *Registry) ResolveTargets(rawHarness string) (string, []Adapter, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	key := strings.ToLower(strings.TrimSpace(rawHarness))
	if mapped, ok := r.aliases[key]; ok {
		key = mapped
	}

	if members, ok := r.composites[key]; ok {
		out := make([]Adapter, 0, len(members))
		for _, m := range members {
			if a, exists := r.adapters[m]; exists {
				out = append(out, a)
			}
		}
		if len(out) == 0 {
			return "", nil, fmt.Errorf("composite harness %q has no registered adapters", key)
		}
		return key, out, nil
	}

	if a, ok := r.adapters[key]; ok {
		return key, []Adapter{a}, nil
	}

	return "", nil, fmt.Errorf("unsupported harness %q (supported: %s)", rawHarness, strings.Join(r.supportedNamesLocked(), ", "))
}

func (r *Registry) supportedNamesLocked() []string {
	seen := make(map[string]bool)
	var out []string
	for k := range r.composites {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	for k := range r.adapters {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// AntigravityCLIAdapter implements Adapter for Antigravity CLI (~/.gemini/antigravity-cli/settings.json).
type AntigravityCLIAdapter struct{}

func (a *AntigravityCLIAdapter) Name() string    { return appconfig.HarnessCLI }
func (a *AntigravityCLIAdapter) Surface() string { return "cli" }
func (a *AntigravityCLIAdapter) DefaultConfigPath(geminiDir, homeDir string) string {
	if geminiDir == "" {
		geminiDir = filepath.Join(homeDir, ".gemini")
	}
	return appconfig.DefaultCLISettingsPath(geminiDir)
}
func (a *AntigravityCLIAdapter) ShouldTarget(requestedHarness, configPath string, explicitPath bool) bool {
	return requestedHarness == appconfig.HarnessBoth || requestedHarness == appconfig.HarnessCLI || explicitPath
}
func (a *AntigravityCLIAdapter) ExtractAllowSet(configPath string) (map[string]bool, bool, error) {
	data, err := os.ReadFile(configPath)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]bool{}, false, nil
		}
		return nil, true, fmt.Errorf("read CLI settings %s: %w", configPath, err)
	}
	var settings map[string]interface{}
	if err := json.Unmarshal(data, &settings); err != nil {
		return nil, true, fmt.Errorf("parse CLI settings %s: %w", configPath, err)
	}
	allowSet := make(map[string]bool)
	if pMap, ok := settings["permissions"].(map[string]interface{}); ok {
		if allowList, ok := pMap["allow"].([]interface{}); ok {
			for _, item := range allowList {
				if s, ok := item.(string); ok && s != "" {
					allowSet[s] = true
				}
			}
		}
	}
	return allowSet, true, nil
}
func (a *AntigravityCLIAdapter) MergePermissions(configPath string, perms []string, _ []string, dryRun, noBackup bool) (MergeOutcome, error) {
	outcome := MergeOutcome{ConfigPath: configPath}
	settings := make(map[string]interface{})
	if data, err := os.ReadFile(configPath); err == nil {
		if err := json.Unmarshal(data, &settings); err != nil {
			return outcome, fmt.Errorf("parse CLI settings %s: %w", configPath, err)
		}
		outcome.Existed = true
	} else if !os.IsNotExist(err) {
		return outcome, fmt.Errorf("read CLI settings %s: %w", configPath, err)
	}

	permMap, ok := settings["permissions"].(map[string]interface{})
	if !ok {
		permMap = make(map[string]interface{})
		settings["permissions"] = permMap
	}
	seen := make(map[string]bool)
	var merged []string
	if existing, ok := permMap["allow"].([]interface{}); ok {
		for _, item := range existing {
			if s, ok := item.(string); ok && !seen[s] {
				seen[s] = true
				merged = append(merged, s)
			}
		}
	}
	for _, p := range perms {
		if p != "" && !seen[p] {
			seen[p] = true
			merged = append(merged, p)
			outcome.AddedPermissions = append(outcome.AddedPermissions, p)
			outcome.Modified = true
		}
	}
	permMap["allow"] = merged

	if dryRun {
		return outcome, nil
	}
	if outcome.Existed && !noBackup {
		ts := time.Now().Format("20060102_150405")
		backup := fmt.Sprintf("%s.bak.%s", configPath, ts)
		if raw, err := os.ReadFile(configPath); err == nil {
			_ = os.WriteFile(backup, raw, 0644)
			outcome.BackupPath = backup
		}
	}
	if err := os.MkdirAll(filepath.Dir(configPath), 0755); err != nil {
		return outcome, fmt.Errorf("mkdir CLI settings dir: %w", err)
	}
	encoded, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return outcome, fmt.Errorf("marshal CLI settings: %w", err)
	}
	if err := os.WriteFile(configPath, encoded, 0644); err != nil {
		return outcome, fmt.Errorf("write CLI settings %s: %w", configPath, err)
	}
	return outcome, nil
}

// AntigravityAppAdapter implements Adapter for Antigravity App (~/.gemini/config/config.json).
type AntigravityAppAdapter struct{}

func (a *AntigravityAppAdapter) Name() string    { return appconfig.HarnessApp }
func (a *AntigravityAppAdapter) Surface() string { return "app" }
func (a *AntigravityAppAdapter) DefaultConfigPath(geminiDir, homeDir string) string {
	if geminiDir == "" {
		geminiDir = filepath.Join(homeDir, ".gemini")
	}
	return appconfig.DefaultAppConfigPath(geminiDir)
}
func (a *AntigravityAppAdapter) ShouldTarget(requestedHarness, configPath string, explicitPath bool) bool {
	return appconfig.ShouldTargetApp(requestedHarness, configPath, explicitPath)
}
func (a *AntigravityAppAdapter) ExtractAllowSet(configPath string) (map[string]bool, bool, error) {
	cfg, existed, err := appconfig.ReadConfig(configPath)
	if err != nil {
		return nil, existed, err
	}
	return appconfig.ExtractGlobalAllowSet(cfg), existed, nil
}
func (a *AntigravityAppAdapter) MergePermissions(configPath string, perms []string, enablePlugins []string, dryRun, noBackup bool) (MergeOutcome, error) {
	outcome := MergeOutcome{ConfigPath: configPath}
	cfg, existed, err := appconfig.ReadConfig(configPath)
	if err != nil {
		return outcome, err
	}
	outcome.Existed = existed
	if cfg == nil {
		cfg = make(map[string]interface{})
	}
	added, modified := appconfig.MergeGovernance(cfg, appconfig.MergeGovernanceOptions{
		Permissions:   perms,
		EnablePlugins: enablePlugins,
		ApplyDefaults: true,
	})
	outcome.AddedPermissions = added
	outcome.Modified = modified

	if dryRun {
		return outcome, nil
	}
	backup, err := appconfig.WriteConfig(configPath, cfg, existed, !noBackup)
	if err != nil {
		return outcome, err
	}
	outcome.BackupPath = backup
	return outcome, nil
}
