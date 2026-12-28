package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type stubAdapter struct {
	name string
}

func (s *stubAdapter) Name() string                                          { return s.name }
func (s *stubAdapter) Surface() string                                       { return "cli" }
func (s *stubAdapter) DefaultConfigPath(_, homeDir string) string            { return filepath.Join(homeDir, ".stub.json") }
func (s *stubAdapter) ShouldTarget(req, _ string, _ bool) bool               { return req == s.name }
func (s *stubAdapter) ExtractAllowSet(_ string) (map[string]bool, bool, error) { return map[string]bool{}, false, nil }
func (s *stubAdapter) MergePermissions(p string, _ []string, _ []string, _, _ bool) (MergeOutcome, error) {
	return MergeOutcome{ConfigPath: p}, nil
}

func TestDefaultRegistryResolveTargets(t *testing.T) {
	reg := DefaultRegistry()

	// Composite default ("", "antigravity", "all") -> CLI + App in deterministic order
	for _, raw := range []string{"", "antigravity", "all"} {
		canonical, targets, err := reg.ResolveTargets(raw)
		if err != nil {
			t.Fatalf("ResolveTargets(%q) failed: %v", raw, err)
		}
		if canonical != "antigravity" || len(targets) != 2 || targets[0].Name() != "antigravity-cli" || targets[1].Name() != "antigravity-app" {
			t.Errorf("ResolveTargets(%q) = (%q, %d targets), want antigravity [cli, app]", raw, canonical, len(targets))
		}
	}

	// Single harness overrides and aliases
	cCLI, tCLI, err := reg.ResolveTargets("agy")
	if err != nil || cCLI != "antigravity-cli" || len(tCLI) != 1 {
		t.Errorf("ResolveTargets(agy) failed: (%q, %d, %v)", cCLI, len(tCLI), err)
	}
	cApp, tApp, err := reg.ResolveTargets("app")
	if err != nil || cApp != "antigravity-app" || len(tApp) != 1 {
		t.Errorf("ResolveTargets(app) failed: (%q, %d, %v)", cApp, len(tApp), err)
	}

	// Extensibility seam: registering a future harness (e.g. claude-code) works without modifying core code
	if err := reg.Register(&stubAdapter{name: "claude-code"}); err != nil {
		t.Fatalf("Register(claude-code) failed: %v", err)
	}
	cCustom, tCustom, err := reg.ResolveTargets("claude-code")
	if err != nil || cCustom != "claude-code" || len(tCustom) != 1 {
		t.Errorf("ResolveTargets(claude-code) failed: (%q, %d, %v)", cCustom, len(tCustom), err)
	}

	// Guarded failures
	if err := reg.Register(nil); err == nil {
		t.Errorf("expected error registering nil adapter")
	}
	if err := reg.Register(&stubAdapter{name: "   "}); err == nil {
		t.Errorf("expected error registering empty adapter name")
	}
	if _, _, err := reg.ResolveTargets("unsupported-harness"); err == nil {
		t.Errorf("expected error resolving unsupported harness")
	}
}

func TestAdaptersMergeAndExtract(t *testing.T) {
	tempDir := t.TempDir()

	// 1. CLI Adapter round-trip + backup + dry-run
	cliPath := filepath.Join(tempDir, "settings.json")
	_ = os.WriteFile(cliPath, []byte(`{"permissions":{"allow":["command(custom_cli)"]}}`), 0644)
	cliAdapter := &AntigravityCLIAdapter{}

	dryCLI, err := cliAdapter.MergePermissions(cliPath, []string{"command(git status)"}, nil, true, false)
	if err != nil || len(dryCLI.AddedPermissions) != 1 || dryCLI.BackupPath != "" {
		t.Errorf("unexpected CLI dry-run outcome: %+v, err=%v", dryCLI, err)
	}
	realCLI, err := cliAdapter.MergePermissions(cliPath, []string{"command(git status)"}, nil, false, false)
	if err != nil || realCLI.BackupPath == "" {
		t.Fatalf("CLI MergePermissions failed: %+v, err=%v", realCLI, err)
	}
	cliAllow, existed, err := cliAdapter.ExtractAllowSet(cliPath)
	if err != nil || !existed || !cliAllow["command(custom_cli)"] || !cliAllow["command(git status)"] {
		t.Errorf("CLI ExtractAllowSet mismatch: allow=%v existed=%v err=%v", cliAllow, existed, err)
	}

	// 2. App Adapter round-trip + malformed JSON guarded failure
	appPath := filepath.Join(tempDir, "config.json")
	_ = os.WriteFile(appPath, []byte(`{"userSettings":{"globalPermissionGrants":{"allow":["command(custom_app)"]}}}`), 0600)
	appAdapter := &AntigravityAppAdapter{}

	realApp, err := appAdapter.MergePermissions(appPath, []string{"command(git status)"}, []string{"quota-guardian"}, false, false)
	if err != nil || realApp.BackupPath == "" {
		t.Fatalf("App MergePermissions failed: %+v, err=%v", realApp, err)
	}
	appAllow, appExisted, err := appAdapter.ExtractAllowSet(appPath)
	if err != nil || !appExisted || !appAllow["command(custom_app)"] || !appAllow["command(git status)"] {
		t.Errorf("App ExtractAllowSet mismatch: allow=%v existed=%v err=%v", appAllow, appExisted, err)
	}

	// Guarded failure: malformed App config refuses overwrite
	badAppPath := filepath.Join(tempDir, "bad_config.json")
	_ = os.WriteFile(badAppPath, []byte(`{broken`), 0600)
	if _, err := appAdapter.MergePermissions(badAppPath, []string{"command(ls)"}, nil, false, false); err == nil || !strings.Contains(err.Error(), "malformed JSON") {
		t.Errorf("expected malformed JSON guarded failure, got %v", err)
	}
}
