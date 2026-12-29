package hook

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Cooper-Wallace/agentkit/cli/internal/task"
)

type hookMockRunner struct {
	fn func(ctx context.Context, name string, args ...string) ([]byte, error)
}

func (m *hookMockRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return m.fn(ctx, name, args...)
}

// AC-TASK-6: SessionStart task sync skips subagents/non-git/AgentVault, spawns detached or falls back inline <=2s.
func TestTaskSessionSyncHook(t *testing.T) {
	vaultDir := t.TempDir()
	t.Setenv("AGENTKIT_VAULT_PATH", vaultDir)
	t.Setenv("AGENTKIT_SKIP_TASK_SYNC", "")
	t.Setenv("AGENTKIT_TASK_SYNC_MODE", "")

	origDetect := taskSyncDetectRepo
	origSpawn := taskSyncSpawnDetach
	origRunner := taskSyncRunner
	origResolve := taskSyncResolveBin
	t.Cleanup(func() {
		taskSyncDetectRepo = origDetect
		taskSyncSpawnDetach = origSpawn
		taskSyncRunner = origRunner
		taskSyncResolveBin = origResolve
	})

	// 1. Dry-run
	var out bytes.Buffer
	if code := TaskSessionSync([]string{"--dry-run"}, nil, &out); code != 0 || !strings.Contains(out.String(), `"dry-run"`) {
		t.Fatalf("dry-run failed: code=%d out=%s", code, out.String())
	}

	// 2. Subagent must be skipped immediately (both parentConversationId and isSubagent)
	out.Reset()
	subIn := strings.NewReader(`{"workspacePaths":["/tmp/repo"],"parentConversationId":"parent-123"}`)
	if code := TaskSessionSync(nil, subIn, &out); code != 0 || strings.TrimSpace(out.String()) != "{}" {
		t.Fatalf("expected subagent skip '{}', got code=%d out=%s", code, out.String())
	}
	out.Reset()
	subFlagIn := strings.NewReader(`{"workspacePaths":["/tmp/repo"],"isSubagent":true}`)
	if code := TaskSessionSync(nil, subFlagIn, &out); code != 0 || strings.TrimSpace(out.String()) != "{}" {
		t.Fatalf("expected isSubagent skip '{}', got code=%d out=%s", code, out.String())
	}

	// 3. AgentVault workspace itself must be skipped (Windows-safe JSON encoding)
	out.Reset()
	vaultPayload, _ := json.Marshal(map[string]any{"workspacePaths": []string{vaultDir}})
	if code := TaskSessionSync(nil, bytes.NewReader(vaultPayload), &out); code != 0 || strings.TrimSpace(out.String()) != "{}" {
		t.Fatalf("expected AgentVault self-skip '{}', got code=%d out=%s", code, out.String())
	}

	// 4. Non-git workspace skipped
	taskSyncDetectRepo = func(dir string) task.RepoContext {
		return task.RepoContext{IsGitRepo: false}
	}
	out.Reset()
	if code := TaskSessionSync(nil, strings.NewReader(`{"workspacePaths":["/tmp/not-a-repo"]}`), &out); code != 0 || strings.TrimSpace(out.String()) != "{}" {
		t.Fatalf("expected non-git skip '{}', got code=%d out=%s", code, out.String())
	}

	// 5. Detached spawn succeeds on stale Git repo -> injects summary + background refresh hint
	store := task.NewStore(vaultDir)
	created, _, err := store.AddTask(&task.Task{
		Project:    "agentkit",
		Title:      "Implement task hook",
		Complexity: task.ComplexityMed,
	})
	if err != nil {
		t.Fatal(err)
	}

	spawned := false
	taskSyncDetectRepo = func(dir string) task.RepoContext {
		return task.RepoContext{IsGitRepo: true, Project: "agentkit", GitHubRepo: "Cooper-Wallace/agentkit"}
	}
	taskSyncResolveBin = func() string { return "/usr/local/bin/agentkit" }
	taskSyncSpawnDetach = func(bin, v, p, r string) error {
		spawned = true
		return nil
	}

	out.Reset()
	if code := TaskSessionSync(nil, strings.NewReader(`{"workspacePaths":["/tmp/agentkit"]}`), &out); code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}
	if !spawned {
		t.Fatalf("expected detached sync spawn on stale repo")
	}
	if !strings.Contains(out.String(), created.ID) || !strings.Contains(out.String(), "running in background") {
		t.Fatalf("expected ready task and background refresh note, got: %s", out.String())
	}

	// 6. Guarded fallback: when detached spawn fails, falls back to bounded inline <=2s sync
	taskSyncSpawnDetach = func(bin, v, p, r string) error {
		return errors.New("fork disabled")
	}
	taskSyncRunner = &hookMockRunner{
		fn: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			return []byte(`[{"number":77,"title":"Inline synced issue","state":"OPEN","url":"https://github.com/Cooper-Wallace/agentkit/issues/77","body":"","updatedAt":"2026-12-29T00:00:00Z","labels":[]}]`), nil
		},
	}

	out.Reset()
	if code := TaskSessionSync(nil, strings.NewReader(`{"workspacePaths":["/tmp/agentkit"]}`), &out); code != 0 {
		t.Fatalf("expected exit 0 on inline fallback, got %d", code)
	}
	if !strings.Contains(out.String(), "synced from GitHub") || !strings.Contains(out.String(), "2 ready") {
		t.Fatalf("expected inline fallback to import issue #77 and report 2 ready, got: %s", out.String())
	}

	// 7. Fresh TTL check: second run within 5m must NOT spawn or run gh
	spawned = false
	taskSyncSpawnDetach = func(bin, v, p, r string) error {
		spawned = true
		return nil
	}
	out.Reset()
	if code := TaskSessionSync(nil, strings.NewReader(`{"workspacePaths":["/tmp/agentkit"]}`), &out); code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}
	if spawned {
		t.Fatalf("expected fresh TTL to skip background spawn")
	}

	// 8. Env bypass skips cleanly
	t.Setenv("AGENTKIT_SKIP_TASK_SYNC", "1")
	out.Reset()
	if code := TaskSessionSync(nil, strings.NewReader(`{"workspacePaths":["/tmp/agentkit"]}`), &out); code != 0 || strings.TrimSpace(out.String()) != "{}" {
		t.Fatalf("expected bypass '{}', got: %s", out.String())
	}
}

// AC-TASK-7: PreToolUse disjoint-file guard (advisory default, hard deny under AGENTKIT_TASK_STRICT_FILES=1).
func TestGuardTaskFilesHook(t *testing.T) {
	vaultDir := t.TempDir()
	t.Setenv("AGENTKIT_VAULT_PATH", vaultDir)
	t.Setenv("AGENTKIT_TASK_FILE_GUARD", "")
	t.Setenv("AGENTKIT_TASK_STRICT_FILES", "")

	origDetect := taskFileGuardDetectRepo
	t.Cleanup(func() { taskFileGuardDetectRepo = origDetect })
	taskFileGuardDetectRepo = func(dir string) task.RepoContext {
		return task.RepoContext{IsGitRepo: true, Project: "agentkit"}
	}

	// Dry-run
	var out bytes.Buffer
	if code := GuardTaskFiles([]string{"--dry-run"}, nil, &out); code != 0 || !strings.Contains(out.String(), `"dry-run"`) {
		t.Fatalf("dry-run failed: %s", out.String())
	}

	// Non-spawning swarm action always passes through
	out.Reset()
	swarmStatus := `{"toolCall":{"name":"swarm","args":{"action":"status"}},"workspacePaths":["/tmp/agentkit"]}`
	if code := GuardTaskFiles(nil, strings.NewReader(swarmStatus), &out); code != 0 || !strings.Contains(out.String(), `"decision":"allow"`) {
		t.Fatalf("expected swarm status allow, got: %s", out.String())
	}

	store := task.NewStore(vaultDir)
	t1, _, _ := store.AddTask(&task.Task{
		Project: "agentkit",
		Title:   "Worker 1",
		Files:   []string{"cli/internal/task/store.go"},
	})
	t2, _, _ := store.AddTask(&task.Task{
		Project: "agentkit",
		Title:   "Worker 2",
		Files:   []string{"cli/internal/task/*.go"},
	})
	_, _, _ = store.ClaimTask("agentkit", t1.ID, task.ClaimOptions{ClaimedBy: "w1"})

	// Advisory warning by default when prompt references [task: t2.ID]
	out.Reset()
	payload := `{"toolCall":{"name":"invoke_subagent","args":{"Prompt":"[complexity: med] [task: ` + t2.ID + `] Implement feature"}},"workspacePaths":["/tmp/agentkit"]}`
	if code := GuardTaskFiles(nil, strings.NewReader(payload), &out); code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}
	var resp guardTaskFilesResponse
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON response: %v (%s)", err, out.String())
	}
	if resp.Decision != "allow" || !strings.Contains(resp.Reason, "ADVISORY") {
		t.Fatalf("expected advisory allow, got %+v", resp)
	}

	// Hard deny when AGENTKIT_TASK_STRICT_FILES=1
	t.Setenv("AGENTKIT_TASK_STRICT_FILES", "1")
	out.Reset()
	if code := GuardTaskFiles(nil, strings.NewReader(payload), &out); code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}
	resp = guardTaskFilesResponse{}
	_ = json.Unmarshal(out.Bytes(), &resp)
	if resp.Decision != "deny" || !strings.Contains(resp.Reason, "DENIED") {
		t.Fatalf("expected strict deny, got %+v", resp)
	}

	// Bypass env allows even in strict mode
	t.Setenv("AGENTKIT_TASK_FILE_GUARD", "off")
	out.Reset()
	if code := GuardTaskFiles(nil, strings.NewReader(payload), &out); code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}
	resp = guardTaskFilesResponse{}
	_ = json.Unmarshal(out.Bytes(), &resp)
	if resp.Decision != "allow" || !strings.Contains(resp.Reason, "Bypassed") {
		t.Fatalf("expected bypassed allow, got %+v", resp)
	}

	// Ensure parseDurationEnv handles invalid durations safely
	t.Setenv("AGENTKIT_TASK_SYNC_TTL", "not-a-duration")
	if got := parseDurationEnv("AGENTKIT_TASK_SYNC_TTL", 5*time.Minute); got != 5*time.Minute {
		t.Fatalf("expected fallback 5m, got %v", got)
	}
}

func TestMultiRootWorkspaceSkipsLeadingAgentVault(t *testing.T) {
	vaultDir := t.TempDir()
	t.Setenv("AGENTKIT_VAULT_PATH", vaultDir)
	t.Setenv("AGENTKIT_TASK_SYNC_MODE", "")
	t.Setenv("AGENTKIT_TASK_STRICT_FILES", "")
	t.Setenv("AGENTKIT_TASK_FILE_GUARD", "")

	origSyncDetect := taskSyncDetectRepo
	origGuardDetect := taskFileGuardDetectRepo
	origSpawn := taskSyncSpawnDetach
	origBin := taskSyncResolveBin
	defer func() {
		taskSyncDetectRepo = origSyncDetect
		taskFileGuardDetectRepo = origGuardDetect
		taskSyncSpawnDetach = origSpawn
		taskSyncResolveBin = origBin
	}()

	detectFn := func(dir string) task.RepoContext {
		switch dir {
		case "/tmp/agentkit":
			return task.RepoContext{IsGitRepo: true, RootDir: dir, Project: "agentkit", GitHubRepo: "Cooper-Wallace/agentkit"}
		case "/tmp/repokit":
			return task.RepoContext{IsGitRepo: true, RootDir: dir, Project: "repokit", GitHubRepo: "Cooper-Wallace/repokit"}
		default:
			return task.RepoContext{IsGitRepo: false}
		}
	}
	taskSyncDetectRepo = detectFn
	taskFileGuardDetectRepo = detectFn
	taskSyncResolveBin = func() string { return "/usr/local/bin/agentkit" }

	var spawnedProjects []string
	taskSyncSpawnDetach = func(bin, vPath, proj, repo string) error {
		spawnedProjects = append(spawnedProjects, proj)
		return nil
	}

	// Seed claimed overlapping tasks in repokit (the 3rd workspace path, after AgentVault and agentkit)
	store := task.NewStore(vaultDir)
	r1, _, _ := store.AddTask(&task.Task{Project: "repokit", Title: "R1", Files: []string{"src/a.go"}})
	r2, _, _ := store.AddTask(&task.Task{Project: "repokit", Title: "R2", Files: []string{"src/*.go"}})
	_, _, _ = store.ClaimTask("repokit", r1.ID, task.ClaimOptions{ClaimedBy: "w1"})
	_, _, _ = store.ClaimTask("repokit", r2.ID, task.ClaimOptions{ClaimedBy: "w2"})

	// 1. TaskSessionSync skips AgentVault at index 0 and refreshes both agentkit and repokit
	syncPayloadBytes, _ := json.Marshal(map[string]any{
		"workspacePaths": []string{vaultDir, "/tmp/agentkit", "/tmp/repokit"},
	})
	var out bytes.Buffer
	if code := TaskSessionSync(nil, bytes.NewReader(syncPayloadBytes), &out); code != 0 {
		t.Fatalf("multi-root TaskSessionSync failed: %d", code)
	}
	if len(spawnedProjects) != 2 || spawnedProjects[0] != "agentkit" || spawnedProjects[1] != "repokit" {
		t.Fatalf("expected detached sync for agentkit and repokit (skipping AgentVault), got %v", spawnedProjects)
	}
	if !strings.Contains(out.String(), "agentkit:") || !strings.Contains(out.String(), "repokit:") {
		t.Fatalf("expected multi-repo summary, got: %s", out.String())
	}

	// 2. GuardTaskFiles skips AgentVault at index 0 and detects overlap in repokit
	guardPayloadBytes, _ := json.Marshal(map[string]any{
		"toolCall":       map[string]any{"name": "invoke_subagent", "args": map[string]any{"Prompt": "[complexity: med] work"}},
		"workspacePaths": []string{vaultDir, "/tmp/agentkit", "/tmp/repokit"},
	})
	out.Reset()
	if code := GuardTaskFiles(nil, bytes.NewReader(guardPayloadBytes), &out); code != 0 {
		t.Fatalf("multi-root GuardTaskFiles failed: %d", code)
	}
	var resp guardTaskFilesResponse
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("invalid guard JSON: %v", err)
	}
	if resp.Decision != "allow" || !strings.Contains(resp.Reason, "ADVISORY (repokit)") {
		t.Fatalf("expected advisory for repokit across multi-root workspace, got %+v", resp)
	}
}
