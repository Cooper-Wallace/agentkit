package hook

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func repoScriptPath(t *testing.T, rel string) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "..", "..", rel))
	if err != nil {
		t.Fatalf("resolve script path: %v", err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("script missing at %s: %v", p, err)
	}
	return p
}

func runHookScript(t *testing.T, scriptPath string, env []string, stdinPayload string) map[string]any {
	t.Helper()
	cmd := exec.Command("bash", scriptPath)
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin = strings.NewReader(stdinPayload)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("script %s failed: %v\noutput: %s", scriptPath, err, string(out))
	}
	var resp map[string]any
	if err := json.Unmarshal(bytesTrimSpace(out), &resp); err != nil {
		t.Fatalf("script %s produced invalid JSON: %v\noutput: %s", scriptPath, err, string(out))
	}
	return resp
}

func bytesTrimSpace(b []byte) []byte {
	return []byte(strings.TrimSpace(string(b)))
}

func TestVerifyCleanCompletionFullyIdle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bash hook scripts run on Unix")
	}
	scriptPath := repoScriptPath(t, "harness/plugins/autonomous-orchestrator/scripts/verify-clean-completion.sh")

	// Create a dirty git repository in TempDir
	repoDir := t.TempDir()
	for _, args := range [][]string{
		{"init"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repoDir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}
	if err := os.WriteFile(filepath.Join(repoDir, "dirty.txt"), []byte("uncommitted"), 0644); err != nil {
		t.Fatal(err)
	}

	// 1. fullyIdle: false -> yields cleanly with decision: "stop" even when repo is dirty
	payloadNotIdle, _ := json.Marshal(map[string]any{
		"terminationReason": "NO_TOOL_CALL",
		"fullyIdle":         false,
		"workspacePaths":    []string{repoDir},
	})
	respNotIdle := runHookScript(t, scriptPath, []string{"AGY_VERIFY_RUNNING=0", "AGY_ALLOW_DIRTY_STOP=0"}, string(payloadNotIdle))
	if respNotIdle["decision"] != "stop" {
		t.Errorf("expected stop when fullyIdle=false, got %+v", respNotIdle)
	}

	// 2. fullyIdle: true -> blocks dirty working tree with decision: "continue"
	payloadIdle, _ := json.Marshal(map[string]any{
		"terminationReason": "NO_TOOL_CALL",
		"fullyIdle":         true,
		"workspacePaths":    []string{repoDir},
	})
	respIdle := runHookScript(t, scriptPath, []string{"AGY_VERIFY_RUNNING=0", "AGY_ALLOW_DIRTY_STOP=0"}, string(payloadIdle))
	if respIdle["decision"] != "continue" {
		t.Errorf("expected continue on dirty repo when fullyIdle=true, got %+v", respIdle)
	}
}

func TestGuardSubagentDelegationPolicies(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bash hook scripts run on Unix")
	}
	scriptPath := repoScriptPath(t, "harness/plugins/autonomous-orchestrator/scripts/guard-subagent-delegation.sh")

	projectFilePayload := `{"modelName":"Gemini Neon (High)","toolCall":{"args":{"Path":"/tmp/project/main.go"}}}`
	carbonRootPayload := `{"modelName":"Gemini Carbon (High)","toolCall":{"args":{"Path":"/tmp/project/main.go"}}}`
	vaultFilePayload := `{"modelName":"Gemini Carbon (High)","toolCall":{"args":{"Path":"` + filepath.Join(os.Getenv("HOME"), "Documents", "AgentVault", "Projects", "agentkit.md") + `"}}}`

	// 1. Default (balanced) allows Gemini Neon, blocks Gemini Carbon
	respNeonBalanced := runHookScript(t, scriptPath, []string{"AGENTKIT_DELEGATION_POLICY=balanced", "AGY_ALLOW_ROOT_EDIT=0", "AGENTKIT_ALLOW_ROOT_EDIT=0"}, projectFilePayload)
	if respNeonBalanced["decision"] != "allow" {
		t.Errorf("balanced policy should allow Neon, got %+v", respNeonBalanced)
	}
	respCarbonBalanced := runHookScript(t, scriptPath, []string{"AGENTKIT_DELEGATION_POLICY=balanced", "AGY_ALLOW_ROOT_EDIT=0", "AGENTKIT_ALLOW_ROOT_EDIT=0"}, carbonRootPayload)
	if respCarbonBalanced["decision"] != "deny" {
		t.Errorf("balanced policy should deny standalone Carbon root, got %+v", respCarbonBalanced)
	}

	// 2. strict policy blocks Neon root session too, unless IS_SUBAGENT=1 or IS_SWARM_WORKER=1
	respNeonStrict := runHookScript(t, scriptPath, []string{"AGENTKIT_DELEGATION_POLICY=strict", "AGY_ALLOW_ROOT_EDIT=0", "AGENTKIT_ALLOW_ROOT_EDIT=0", "IS_SUBAGENT=0", "IS_SWARM_WORKER=0"}, projectFilePayload)
	if respNeonStrict["decision"] != "deny" {
		t.Errorf("strict policy should deny Neon root session, got %+v", respNeonStrict)
	}
	respSwarmWorkerStrict := runHookScript(t, scriptPath, []string{"AGENTKIT_DELEGATION_POLICY=strict", "IS_SWARM_WORKER=1"}, projectFilePayload)
	if respSwarmWorkerStrict["decision"] != "allow" {
		t.Errorf("strict policy should allow swarm worker, got %+v", respSwarmWorkerStrict)
	}

	// 3. Vault edits always allowed even under strict policy on Carbon root
	respVaultStrict := runHookScript(t, scriptPath, []string{"AGENTKIT_DELEGATION_POLICY=strict"}, vaultFilePayload)
	if respVaultStrict["decision"] != "allow" {
		t.Errorf("AgentVault edits should always be allowed, got %+v", respVaultStrict)
	}

	// 4. off policy allows Carbon root edits
	respOff := runHookScript(t, scriptPath, []string{"AGENTKIT_DELEGATION_POLICY=off"}, carbonRootPayload)
	if respOff["decision"] != "allow" {
		t.Errorf("off policy should allow root edits, got %+v", respOff)
	}
}

func TestGuardGitOperationsBlocksGhMergeAndDelete(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bash hook scripts run on Unix")
	}
	scriptPath := repoScriptPath(t, "harness/plugins/autonomous-orchestrator/scripts/guard-git-operations.sh")

	for _, cmd := range []string{
		"gh pr merge 42 --squash",
		"gh pr merge --auto 42",
		"gh repo delete Cooper-Wallace/demo --yes",
	} {
		payload, _ := json.Marshal(map[string]any{
			"toolCall": map[string]any{
				"args": map[string]any{"CommandLine": cmd},
			},
		})
		resp := runHookScript(t, scriptPath, nil, string(payload))
		if resp["decision"] != "deny" {
			t.Errorf("expected guard-git-operations.sh to deny %q, got %+v", cmd, resp)
		}
	}

	for _, cmd := range []string{
		"gh pr checks 42 --repo Cooper-Wallace/agentkit",
		"gh pr create --title 'feat(x): y' --body-file /tmp/body.md",
		"git push -u origin feat/gh-regex",
	} {
		payload, _ := json.Marshal(map[string]any{
			"toolCall": map[string]any{
				"args": map[string]any{"CommandLine": cmd},
			},
		})
		resp := runHookScript(t, scriptPath, nil, string(payload))
		if resp["decision"] != "allow" {
			t.Errorf("expected guard-git-operations.sh to allow %q, got %+v", cmd, resp)
		}
	}
}
