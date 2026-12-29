package appconfig

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestNormalizeHarness(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", HarnessBoth},
		{"antigravity", HarnessBoth},
		{"all", HarnessBoth},
		{"antigravity-cli", HarnessCLI},
		{"cli", HarnessCLI},
		{"agy", HarnessCLI},
		{"antigravity-app", HarnessApp},
		{"app", HarnessApp},
		{"  ANTIGRAVITY-APP ", HarnessApp},
	}

	for _, tc := range cases {
		got, err := NormalizeHarness(tc.in)
		if err != nil {
			t.Errorf("NormalizeHarness(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Errorf("NormalizeHarness(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// Guarded failure: invalid harness name
	if _, err := NormalizeHarness("unknown-harness"); err == nil {
		t.Errorf("expected error for unsupported harness name")
	}
}

func TestMergeGovernanceNonDestructive(t *testing.T) {
	raw := `{
  "plugins": {
    "autonomous-orchestrator": { "enabled": false },
    "gmail": {
      "installProvenance": { "installedAt": "2026-12-27T00:00:00Z" },
      "installedFrom": { "id": "gmail", "marketplace": "official", "version": "1.0.0" }
    }
  },
  "sidecars": {
    "swarm/swarm_board": {
      "projectId": "proj-1",
      "resolvedPermissions": {},
      "schemaVersion": 1
    }
  },
  "userSettings": {
    "autoExecutionPolicy": "CASCADE_COMMANDS_AUTO_EXECUTION_PROCEED_IN_SANDBOX",
    "enableTerminalSandbox": true,
    "globalPermissionGrants": {
      "allow": ["command(custom-tool)"],
      "ask": ["command(docker push)"],
      "deny": ["command(sudo)"]
    },
    "nonWorkspaceFileAccessPolicy": "AGENT_SETTING_POLICY_ALLOW",
    "permissionGrantsV2Migrated": true,
    "permissionPreset": "AGENT_PERMISSION_PRESET_DEFAULT",
    "remoteControlEnabled": true,
    "remoteControlHostname": "dev-laptop",
    "sandboxEnabledAtV2Migration": true
  }
}`
	var cfg map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("unmarshal fixture failed: %v", err)
	}

	added, modified := MergeGovernance(cfg, MergeGovernanceOptions{
		Permissions:     []string{"command(git status)", "command(agentkit hook headroom-wrap)", "read_file(/home/dev/Documents/AgentVault)"},
		DenyPermissions: []string{"command(gh pr merge)", "command(gh repo delete)"},
		AskPermissions:  []string{"command(terraform apply)"},
		EnablePlugins:   StandardPlugins,
		ApplyDefaults:   true,
	})
	if !modified {
		t.Errorf("expected modified=true on first merge")
	}
	if len(added) != 3 {
		t.Errorf("expected 3 added permissions, got %d: %v", len(added), added)
	}

	// Verify idempotence on second merge
	added2, modified2 := MergeGovernance(cfg, MergeGovernanceOptions{
		Permissions:     []string{"command(git status)", "command(agentkit hook headroom-wrap)", "read_file(/home/dev/Documents/AgentVault)"},
		DenyPermissions: []string{"command(gh pr merge)", "command(gh repo delete)"},
		AskPermissions:  []string{"command(terraform apply)"},
		EnablePlugins:   StandardPlugins,
		ApplyDefaults:   true,
	})
	if modified2 || len(added2) != 0 {
		t.Errorf("expected idempotent second merge, got modified=%v added=%v", modified2, added2)
	}

	// Verify preserved fields
	sidecars, ok := cfg["sidecars"].(map[string]interface{})
	if !ok || sidecars["swarm/swarm_board"] == nil {
		t.Errorf("sidecars were not preserved")
	}
	plugins := cfg["plugins"].(map[string]interface{})
	if plugins["gmail"] == nil {
		t.Errorf("marketplace plugin gmail was erased")
	}
	for _, p := range StandardPlugins {
		enabled, configured := IsPluginEnabled(cfg, p)
		if !configured || !enabled {
			t.Errorf("expected plugin %q to be enabled, got configured=%v enabled=%v", p, configured, enabled)
		}
	}

	us := cfg["userSettings"].(map[string]interface{})
	if us["remoteControlHostname"] != "dev-laptop" {
		t.Errorf("remoteControlHostname was overwritten: %v", us["remoteControlHostname"])
	}
	if us["nonWorkspaceFileAccessPolicy"] != "AGENT_SETTING_POLICY_ALLOW" {
		t.Errorf("existing nonWorkspaceFileAccessPolicy should be preserved, got %v", us["nonWorkspaceFileAccessPolicy"])
	}

	// Verify round-trip allow, deny, and ask sets include both custom and standard grants
	encoded, _ := json.Marshal(cfg)
	var roundTrip map[string]interface{}
	_ = json.Unmarshal(encoded, &roundTrip)
	allowSet := ExtractGlobalAllowSet(roundTrip)
	for _, expected := range []string{"command(custom-tool)", "command(git status)", "command(agentkit hook headroom-wrap)"} {
		if !allowSet[expected] {
			t.Errorf("expected %q in allow set", expected)
		}
	}
	denySet := ExtractGlobalDenySet(roundTrip)
	for _, expected := range []string{"command(sudo)", "command(gh pr merge)", "command(gh repo delete)"} {
		if !denySet[expected] {
			t.Errorf("expected %q in deny set", expected)
		}
	}
	askSet := ExtractGlobalAskSet(roundTrip)
	for _, expected := range []string{"command(docker push)", "command(terraform apply)"} {
		if !askSet[expected] {
			t.Errorf("expected %q in ask set", expected)
		}
	}
}

func TestHasFileGrant(t *testing.T) {
	home := "/home/dev"
	allow := map[string]bool{
		"read_file(~/Documents/AgentVault)":       true,
		"write_file(/home/dev/Projects/agentkit)": true,
	}

	if !HasFileGrant(allow, "read_file", "/home/dev/Documents/AgentVault", home) {
		t.Errorf("expected tilde path grant to match absolute path")
	}
	if !HasFileGrant(allow, "write_file", "/home/dev/Projects/agentkit", home) {
		t.Errorf("expected absolute path grant to match")
	}
	if HasFileGrant(allow, "write_file", "/home/dev/Documents/AgentVault", home) {
		t.Errorf("unexpected match for missing write_file grant")
	}
}

func TestReadAndWriteConfigGuardedFailures(t *testing.T) {
	tempDir := t.TempDir()

	// 1. Missing file -> (nil, false, nil)
	missingPath := filepath.Join(tempDir, "missing.json")
	cfg, existed, err := ReadConfig(missingPath)
	if err != nil || existed || cfg != nil {
		t.Errorf("expected (nil, false, nil) for missing file, got (%v, %v, %v)", cfg, existed, err)
	}

	// 2. Malformed JSON -> guarded failure error
	badPath := filepath.Join(tempDir, "bad.json")
	if err := os.WriteFile(badPath, []byte(`{"userSettings": [broken`), 0600); err != nil {
		t.Fatal(err)
	}
	_, existed, err = ReadConfig(badPath)
	if err == nil || !existed || !strings.Contains(err.Error(), "malformed JSON") {
		t.Errorf("expected malformed JSON error with existed=true, got existed=%v err=%v", existed, err)
	}

	// 3. Permission denied -> guarded failure error (non-root Unix)
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		deniedPath := filepath.Join(tempDir, "denied.json")
		if err := os.WriteFile(deniedPath, []byte(`{}`), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(deniedPath, 0000); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(deniedPath, 0600)

		_, _, err = ReadConfig(deniedPath)
		if err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("expected permission denied error, got %v", err)
		}
	}

	// 4. WriteConfig creates backup and preserves mode
	goodPath := filepath.Join(tempDir, "config.json")
	if err := os.WriteFile(goodPath, []byte(`{"userSettings":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	backup, err := WriteConfig(goodPath, map[string]interface{}{"userSettings": map[string]interface{}{"enableTerminalSandbox": true}}, true, true)
	if err != nil {
		t.Fatalf("WriteConfig failed: %v", err)
	}
	if backup == "" {
		t.Errorf("expected timestamped backup path")
	}
	if _, err := os.Stat(backup); err != nil {
		t.Errorf("backup file missing at %s: %v", backup, err)
	}
}

func TestDefaultDataDir(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")

	t.Setenv("AGENTKIT_DATA_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	wantDefault := filepath.Join(home, ".local", "share", "agentkit")
	if got := DefaultDataDir(home); got != wantDefault {
		t.Errorf("DefaultDataDir default = %q, want %q", got, wantDefault)
	}

	xdgDir := filepath.Join(t.TempDir(), "xdg-data")
	t.Setenv("XDG_DATA_HOME", xdgDir)
	wantXDG := filepath.Join(xdgDir, "agentkit")
	if got := DefaultDataDir(home); got != wantXDG {
		t.Errorf("DefaultDataDir with XDG_DATA_HOME = %q, want %q", got, wantXDG)
	}

	customDir := filepath.Join(t.TempDir(), "custom-agentkit-data")
	t.Setenv("AGENTKIT_DATA_DIR", customDir)
	if got := DefaultDataDir(home); got != customDir {
		t.Errorf("DefaultDataDir with AGENTKIT_DATA_DIR = %q, want %q", got, customDir)
	}
}

func TestResolveSourceDir(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")

	// 1. Neither fromSource nor sourceDir -> empty, nil
	got, err := ResolveSourceDir(false, "", home)
	if err != nil || got != "" {
		t.Errorf("ResolveSourceDir(false, \"\") = (%q, %v), want (\"\", nil)", got, err)
	}

	// 2. Explicit valid sourceDir
	srcDir := t.TempDir()
	got, err = ResolveSourceDir(false, srcDir, home)
	if err != nil || got != srcDir {
		t.Errorf("ResolveSourceDir(false, %q) = (%q, %v), want %q", srcDir, got, err, srcDir)
	}

	// 3. Guarded failure: non-existent sourceDir
	if _, err := ResolveSourceDir(false, filepath.Join(t.TempDir(), "missing"), home); err == nil {
		t.Errorf("expected error for missing sourceDir")
	}

	// 4. --from-source falls back to ~/Projects/agentkit when CWD is not a repo
	emptyWorkdir := t.TempDir()
	origWD, _ := os.Getwd()
	_ = os.Chdir(emptyWorkdir)
	defer func() { _ = os.Chdir(origWD) }()

	if _, err := ResolveSourceDir(true, "", home); err == nil {
		t.Errorf("expected error when --from-source has no CWD or ~/Projects/agentkit")
	}

	repoDir := filepath.Join(home, "Projects", "agentkit")
	if err := os.MkdirAll(repoDir, 0755); err != nil {
		t.Fatal(err)
	}
	got, err = ResolveSourceDir(true, "", home)
	if err != nil || got != repoDir {
		t.Errorf("ResolveSourceDir(true, \"\") = (%q, %v), want %q", got, err, repoDir)
	}
}
